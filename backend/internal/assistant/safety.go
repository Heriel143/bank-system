package assistant

import (
	"regexp"
	"strings"
)

// What the customer typed, made safe to keep and to show the model: a card
// number or a PIN typed by mistake is replaced before either sees it.
type redacted struct {
	Text   string
	Secret bool // a PIN or a card number was taken out
}

var (
	digitRun = regexp.MustCompile(`\d[\d -]{10,22}\d`)
	// A PIN word, then up to a few words, then 4 to 6 digits: "my PIN is 4821",
	// "nenosiri langu ni 4821", "pin: 4821".
	pinNear = regexp.MustCompile(`(?i)\b(pin|nenosiri|password|passcode|cvv|otp|code|msimbo|nambari ya siri)\b([^\d]{0,24})(\d{3,6})\b`)
	// A message that is nothing but 4 to 6 digits.
	onlyDigits = regexp.MustCompile(`^\s*\d{4,6}\s*$`)
)

// redact takes card numbers, PINs and codes out of text.
func redact(text string) redacted {
	r := redacted{Text: text}
	r.Text = digitRun.ReplaceAllStringFunc(r.Text, func(m string) string {
		digits := strings.Map(func(c rune) rune {
			if c >= '0' && c <= '9' {
				return c
			}
			return -1
		}, m)
		// No card number starts with 0: account numbers here do, and one in
		// ten of them passes the Luhn check by chance.
		if len(digits) >= 12 && len(digits) <= 19 && digits[0] != '0' && luhn(digits) {
			r.Secret = true
			return "[card number]"
		}
		return m
	})
	r.Text = pinNear.ReplaceAllStringFunc(r.Text, func(m string) string {
		r.Secret = true
		sub := pinNear.FindStringSubmatch(m)
		return sub[1] + sub[2] + "[PIN]"
	})
	if onlyDigits.MatchString(r.Text) {
		r.Secret = true
		r.Text = "[PIN]"
	}
	return r
}

func luhn(digits string) bool {
	sum, double := 0, false
	for i := len(digits) - 1; i >= 0; i-- {
		d := int(digits[i] - '0')
		if double {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return sum%10 == 0
}

// The fixed answer when the customer typed a secret. The model never sees
// the message: there's nothing to gain from it, and something to lose.
var secretWarning = map[string]string{
	"en": "Please never share your PIN, password, codes or card number, not even with BOT. I've hidden it, and nobody at Kilele Bank will ever ask for it. If you think someone else knows your PIN, change it in Profile, PIN and phones. What else can I help with?",
	"sw": "Tafadhali usishiriki kamwe PIN, nenosiri, misimbo au namba ya kadi yako, hata na BOT. Nimeificha, na hakuna mtu wa Kilele Bank atakayekuuliza. Ukidhani mtu mwingine anajua PIN yako, ibadilishe kwenye Wasifu, PIN na simu. Nikusaidie nini kingine?",
}

// unsafeAsk catches a reply that asks for a secret: a model talked into it by
// something it read would be phishing in the bank's own voice.
var unsafeAsk = regexp.MustCompile(`(?i)(\b(send|tell|give|share|type|enter|provide|confirm)\b[^.?!]{0,40}\b(pin|password|cvv|otp|sms code|card number)\b)|(\b(nitumie|niambie|nipe|andika|weka|thibitisha)\b[^.?!]{0,40}\b(pin|nenosiri|cvv|msimbo|namba ya kadi)\b)`)

// neverAsk is a reply's own warning not to share, which is fine: "never
// share your PIN" mentions the PIN, and asks for nothing.
var neverAsk = regexp.MustCompile(`(?i)\b(never|don't|do not|usi[a-z]*|kamwe|hatutakuuliza|haitakuuliza)\b`)

// checkReply returns text, or a safe answer in its place if text holds a
// card number or asks for a secret.
func checkReply(text, locale string) (string, bool) {
	if redact(text).Secret && strings.Contains(redact(text).Text, "[card number]") {
		return fallback(locale), false
	}
	for _, m := range unsafeAsk.FindAllStringIndex(text, -1) {
		start := max(0, m[0]-30)
		if !neverAsk.MatchString(text[start:m[1]]) {
			return fallback(locale), false
		}
	}
	return text, true
}

func fallback(locale string) string {
	if locale == "sw" {
		return "Samahani, siwezi kujibu hilo. Kwa msaada zaidi, gusa Mtu ili kuzungumza na mtu wa Kilele Bank."
	}
	return "Sorry, I can't answer that. For more help, tap Person to talk to someone at Kilele Bank."
}
