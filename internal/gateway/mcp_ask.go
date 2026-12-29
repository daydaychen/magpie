package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
)

// A request magpie's own MCP server makes of its client while it answers
// one of the client's (MCP Streamable HTTP): the POST is answered with an
// event stream instead of JSON, the request is one event on it, the client
// POSTs its answer, and the reply ends the stream. The hub asks so for an
// agent's roots (hubRoots).

type mcpExchangeKey struct{}

// mcpExchange is one POST's answer: canStream when the client takes an
// event stream back for it, streamed once the stream has begun.
type mcpExchange struct {
	w         http.ResponseWriter
	canStream bool
	mu        sync.Mutex
	streamed  bool
}

// send writes m as one event of the stream, beginning it.
func (x *mcpExchange) send(m any) {
	b, _ := json.Marshal(m)
	x.mu.Lock()
	defer x.mu.Unlock()
	if !x.streamed {
		h := x.w.Header()
		h.Set("Content-Type", "text/event-stream")
		h.Set("Cache-Control", "no-cache")
		x.w.WriteHeader(http.StatusOK)
		x.streamed = true
	}
	fmt.Fprintf(x.w, "event: message\ndata: %s\n\n", b)
	http.NewResponseController(x.w).Flush()
}

// clientAsked are the requests made of clients, by id, each waiting for its answer.
var clientAsked sync.Map // string(id) -> chan mcpMessage

// clientAnswered hands a client's answer to the request it is of; one of
// nothing asked is let be.
func clientAnswered(m mcpMessage) {
	if ch, ok := clientAsked.LoadAndDelete(string(m.ID)); ok {
		ch.(chan mcpMessage) <- m
	}
}

var errCantAsk = errors.New("the client takes no event stream back")
