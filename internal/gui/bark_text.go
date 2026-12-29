package gui

import (
	"fmt"
)

// barkWords is the daily summary's and the test push's words, in the
// languages the notifications speak. %s is an amount, %d a count.
var barkWords = map[string]map[string]string{
	"en": {"test": "%s is connected: alerts and the daily summary go here."},
	"zh": {"test": "%s 已接通：提醒和每日汇总会发到这里。"},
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
