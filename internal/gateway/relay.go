package gateway

import (
	"net/http"
	"strconv"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// relay answers the client with a reply's events: abort is called when
// there is no answer to give, ended when one was given, before its last
// event goes out.
func relay(w http.ResponseWriter, r *http.Request, from provider.Protocol, name string, req *Request, events <-chan Event, usage *Usage,
	abort, begin func(), ended func(said, stop string, ok bool)) (int, string) {
	return relayFailing(w, r, from, name, req, events, usage, func(int, string) { abort() }, begin, ended)
}

// relayFailing is relay with abort told the status and words the client
// is answered with (bridgeFailed).
func relayFailing(w http.ResponseWriter, r *http.Request, from provider.Protocol, name string, req *Request, events <-chan Event, usage *Usage,
	abort func(code int, msg string), begin func(), ended func(said, stop string, ok bool)) (int, string) {
	stream := req.Stream
	if stream {
		// an error before any of the answer — out of quota, rate limited —
		// is a status, not a stream, so another account can take over
		// — unless the provider is heard from first with nothing of the
		// answer yet, queued or thinking (KAlive): the client is then
		// sent the reply's start and kept alive while it waits, as a
		// translated stream's is, or Codex hangs up at its idle timeout
		// with only comments heard (#2316)
		var head []Event
		alive := false
		for ev := range events {
			if ev.Kind == KAlive {
				alive = true
				break
			}
			head = append(head, ev)
			if ev.Kind != KStart && ev.Kind != KUsage {
				break
			}
		}
		if n := len(head); !alive && (n == 0 || head[n-1].Kind == KError) {
			msg := name + " ended without an answer"
			code := 502
			if n > 0 {
				code, msg = bridgeFailed(name, head[n-1].Text, head[n-1].Status)
				resetsOn(w, head[n-1].Resets)
			}
			abort(code, msg)
			for _, ev := range head {
				if ev.Kind == KStart || ev.Kind == KUsage {
					usage.add(ev.Usage)
				}
			}
			if n > 0 {
				usage.add(Usage{ErrType: head[n-1].Code, RequestID: head[n-1].RequestID})
			}
			return writeError(w, from, code, name+": "+msg), msg
		}
		if begin != nil {
			begin()
		}
		sw := newSSEWriter(w)
		enc := encoder(from, sw, req, usage)
		var failed, said, stop string
		see := func(ev Event) {
			switch ev.Kind {
			case KAlive:
				if sw.quiet() >= keepaliveGap {
					enc.keepalive()
				}
				return
			case KError:
				failed = ev.Text
				// A keepalive may already have sent the 200. Carry the
				// retryable status in the error's text as streamError does.
				ev.Text = saysPassing(ev.Status, ev.Text)
			case KStart, KUsage:
				usage.add(ev.Usage)
				usage.add(Usage{Served: ev.Model, RequestID: ev.RequestID})
			case KText:
				said += ev.Text
			case KStop:
				stop = ev.Stop
			}
			enc.event(ev)
		}
		for _, ev := range head {
			see(ev)
		}
		if alive {
			see(Event{Kind: KAlive})
		}
		// a client waiting on a reply that goes on is kept from its idle
		// timeout while none of it comes (#436)
		relayEvents(events, sw, enc, func(ev Event) bool {
			see(ev)
			return true
		})
		// a reply that ended with neither its stop nor an error was cut
		// short, or never said: finished, it went as the turn's end, the
		// client taking nothing, or part of the answer, for the answer
		if failed == "" && stop == "" && r.Context().Err() == nil {
			see(Event{Kind: KError, Text: name + ": " + unansweredWhy(said), Status: http.StatusBadGateway})
		}
		// before the reply's last event, which the agent may answer at once
		ended(said, stop, failed == "" && r.Context().Err() == nil)
		// an error event already ended the reply in the client's protocol
		if failed == "" {
			enc.finish()
		}
		return 200, failed
	}
	var col collector
	var said, stop string
	for ev := range events {
		switch ev.Kind {
		case KText:
			said += ev.Text
		case KStop:
			stop = ev.Stop
		}
		col.add(ev)
	}
	if col.err == "" && stop == "" && r.Context().Err() == nil {
		// as in a stream: an answer of nothing, the reply's segment
		// closed with nothing said, went as a 200 with content null and
		// no usage (steven_4422)
		col.err, col.errStatus = unansweredWhy(said), http.StatusBadGateway
	}
	if col.err != "" {
		// a status, as in a stream, so another account can take over;
		// what the reply's start used is the failed try's. Words said
		// before the failure are no answer either: handed whole, they
		// went as a 200, the turn's end, and the agent took a reply cut
		// short for a finished one (#4822); nothing has reached the
		// client yet, so it is told the failure, as a translated reply
		// cut short is (errEndedShort)
		code, msg := bridgeFailed(name, col.err, col.errStatus)
		resetsOn(w, col.errResets)
		abort(code, msg)
		usage.add(col.res.Usage)
		usage.add(Usage{ErrType: col.errCode})
		return writeError(w, from, code, name+": "+msg), msg
	}
	ended(said, stop, col.err == "" && r.Context().Err() == nil)
	if begin != nil {
		begin()
	}
	res := col.finish()
	usage.add(res.Usage)
	usage.add(Usage{Served: res.Model})
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(200)
	_, _ = w.Write(renderUsage(from, res, req, usage))
	return 200, col.err
}

// unansweredWhy is the error of a reply that ended with neither its stop
// nor an error: nothing said, or its words cut short.
func unansweredWhy(said string) string {
	if said == "" {
		return "it ended without an answer"
	}
	return errEndedShort.Error()
}

// resetsOn tells restAfter, beside a refusal, when the limit that refused
// it renews (resetsHeader, never sent on to the client).
func resetsOn(w http.ResponseWriter, t time.Time) {
	if t.IsZero() {
		return
	}
	w.Header().Set(resetsHeader, strconv.FormatInt(t.Unix(), 10))
}

// bridgeFailed is the status and words a client is answered with when a
// reply ended in an error before any answer: the status it got, else a
// guess from the words, else 502.
func bridgeFailed(name, msg string, status int) (int, string) {
	switch {
	case status >= 400:
		return status, msg
	case quotaSaid(msg):
		return 429, msg
	case name == "Claude Code" && claudeOffWords.MatchString(msg):
		return http.StatusForbidden, msg
	}
	return 502, msg
}
