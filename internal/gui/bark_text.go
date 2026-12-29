package gui

import (
	"fmt"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// barkNearPct is the share of a window the daily summary calls near its end
// when Settings' Allowance alert is off (with it on, its own share).
const barkNearPct = 80

// barkNearMax is how many near-limit lines a push carries before "and N
// more": a push is read on a lock screen.
const barkNearMax = 8

// barkWords is the daily summary's and the test push's words, in the
// languages the notifications speak. %s is an amount, %d a count.
var barkWords = map[string]map[string]string{
	"en": {
		"title": "magpie · today", "spent": "Spent about %s today · %d requests", "calls": "%d requests today",
		"none": "No requests yet today", "near": "Near the limit:", "clear": "No allowance is near its limit.",
		"more": "…and %d more", "test": "%s is set up: alerts and the daily summary come here.",
	},
	"zh": {
		"title": "magpie · 今日", "spent": "今日约花费 %s · %d 次请求", "calls": "今日 %d 次请求",
		"none": "今天还没有请求", "near": "额度快用完：", "clear": "没有额度接近上限。",
		"more": "…另有 %d 项", "test": "%s 已接通：提醒和每日汇总会发到这里。",
	},
}

func barkWord(lang, key string, args ...any) string {
	s, ok := barkWords[lang][key]
	if !ok {
		s = barkWords["en"][key]
	}
	if len(args) == 0 {
		return s
	}
	return fmt.Sprintf(s, args...)
}

// barkTestText is the push Settings' Test sends to the channel named (Bark,
// Telegram, Discord, Pushover, DingTalk or ServerChan).
func barkTestText(lang, to string) (title, body string) {
	return "magpie", barkWord(lang, "test", to)
}

// channelName is the name an alert channel's Test message calls it by in
// lang, as Settings shows it; "" for none Test sends to.
func channelName(to, lang string) string {
	names := map[string][2]string{ // in English, in Chinese
		"telegram":   {"Telegram", "Telegram"},
		"discord":    {"Discord", "Discord"},
		"pushover":   {"Pushover", "Pushover"},
		"dingtalk":   {"DingTalk", "钉钉"},
		"serverchan": {"ServerChan", "Server酱"},
	}
	n := names[to]
	if lang == "zh" {
		return n[1]
	}
	return n[0]
}

// barkDailyText is the once-a-day push (EV_John_Liu on X): what today cost
// and the windows and balances near their end, each as its alert would say
// it. near is what provider.NearLimits found, bal the balance alert's line.
func barkDailyText(lang string, today usage.Totals, currency string, rate float64, near []provider.QuotaAlert, bal float64, left bool, now time.Time) (title, body string) {
	var lines []string
	switch {
	case today.Calls == 0:
		lines = append(lines, barkWord(lang, "none"))
	case today.Cost > 0:
		c := usage.FormatCost(today.Cost, currency, rate)
		if today.Unpriced > 0 {
			c += "+"
		}
		lines = append(lines, barkWord(lang, "spent", c, today.Calls))
	default:
		lines = append(lines, barkWord(lang, "calls", today.Calls))
	}
	if len(near) == 0 {
		lines = append(lines, barkWord(lang, "clear"))
	} else {
		lines = append(lines, barkWord(lang, "near"))
		for i, a := range near {
			if i == barkNearMax {
				lines = append(lines, barkWord(lang, "more", len(near)-i))
				break
			}
			t, b := alertText(lang, a, bal, left, now)
			lines = append(lines, "· "+t+": "+b)
		}
	}
	return barkWord(lang, "title"), strings.Join(lines, "\n")
}
