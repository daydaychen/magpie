package gui

import (
	"context"

	"github.com/yetone/magpie/internal/bark"
	"github.com/yetone/magpie/internal/chatpush"
	"github.com/yetone/magpie/internal/settings"
)

// barkTarget is where Settings sends pushes, and whether anywhere.
func barkTarget(s settings.Settings) bark.Target {
	return bark.Target{Server: s.BarkServer, Key: s.BarkKey}
}

// channel is one place alerts go beside the system's notifications: Bark,
// a Telegram bot, a Discord webhook (gandli on X), a Pushover app
// (VersunPan on X), a DingTalk robot or a ServerChan SendKey (yingxianyu on
// X).
type channel struct {
	name string
	send func(ctx context.Context, title, body string) error
}

// channels are the ones s has set, each with what it needs to send.
func channels(s settings.Settings) []channel {
	var out []channel
	if t := barkTarget(s); t.On() {
		out = append(out, channel{"bark", func(ctx context.Context, title, body string) error { return bark.Push(ctx, t, title, body) }})
	}
	if t := (chatpush.Telegram{Token: s.TelegramToken, Chat: s.TelegramChat, API: s.TelegramAPI}); t.On() {
		out = append(out, channel{"telegram", func(ctx context.Context, title, body string) error { return chatpush.PushTelegram(ctx, t, title, body) }})
	}
	if d := (chatpush.Discord{Webhook: s.DiscordWebhook}); d.On() {
		out = append(out, channel{"discord", func(ctx context.Context, title, body string) error { return chatpush.PushDiscord(ctx, d, title, body) }})
	}
	if p := (chatpush.Pushover{Token: s.PushoverToken, User: s.PushoverUser}); p.On() {
		out = append(out, channel{"pushover", func(ctx context.Context, title, body string) error { return chatpush.PushPushover(ctx, p, title, body) }})
	}
	if d := (chatpush.DingTalk{Webhook: s.DingTalkWebhook, Secret: s.DingTalkSecret}); d.On() {
		out = append(out, channel{"dingtalk", func(ctx context.Context, title, body string) error { return chatpush.PushDingTalk(ctx, d, title, body) }})
	}
	if c := (chatpush.ServerChan{Key: s.ServerChanKey}); c.On() {
		out = append(out, channel{"serverchan", func(ctx context.Context, title, body string) error {
			return chatpush.PushServerChan(ctx, c, title, body)
		}})
	}
	return out
}

// summaryNeedsChannel turns the daily summary off once the last channel
// it went to is taken away, so one added later starts without it.
func summaryNeedsChannel(s *settings.Settings) {
	if len(channels(*s)) == 0 {
		s.BarkDaily = ""
	}
}
