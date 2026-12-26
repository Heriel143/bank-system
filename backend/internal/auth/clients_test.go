package auth_test

import (
	"bufio"
	"net"
	"strings"
	"testing"

	"github.com/Heriel143/bank-system/backend/internal/auth"
)

// fakeSMTP accepts one message and returns what the client said.
func fakeSMTP(t *testing.T) (addr string, said <-chan []string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	out := make(chan []string, 1)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r, w := bufio.NewReader(conn), conn
		var lines []string
		w.Write([]byte("220 fake\r\n"))
		data := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				break
			}
			line = strings.TrimRight(line, "\r\n")
			lines = append(lines, line)
			switch {
			case data && line == ".":
				data = false
				w.Write([]byte("250 queued\r\n"))
			case data:
			case strings.HasPrefix(line, "EHLO"):
				w.Write([]byte("250 fake\r\n"))
			case strings.HasPrefix(line, "MAIL FROM:<") && !strings.Contains(line, " <"):
				w.Write([]byte("250 ok\r\n"))
			case strings.HasPrefix(line, "MAIL"):
				w.Write([]byte("501 invalid FROM parameter\r\n"))
			case strings.HasPrefix(line, "RCPT"):
				w.Write([]byte("250 ok\r\n"))
			case line == "DATA":
				data = true
				w.Write([]byte("354 go on\r\n"))
			case line == "QUIT":
				w.Write([]byte("221 bye\r\n"))
				out <- lines
				return
			default:
				w.Write([]byte("502 no\r\n"))
			}
		}
		out <- lines
	}()
	return l.Addr().String(), out
}

func TestMailpitMessengerSMS(t *testing.T) {
	t.Parallel()
	addr, said := fakeSMTP(t)
	m := auth.MailpitMessenger{Addr: addr, From: "BOT <no-reply@kilele.test>"}
	if err := m.SMS(t.Context(), "+255754123456", "BOT: your code is 123456."); err != nil {
		t.Fatalf("SMS: %v", err)
	}
	all := strings.Join(<-said, "\n")
	for _, want := range []string{
		"MAIL FROM:<no-reply@kilele.test>",
		"RCPT TO:<255754123456@sms.kilele.test>",
		"From: BOT <no-reply@kilele.test>",
		"BOT: your code is 123456.",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("no %q in:\n%s", want, all)
		}
	}
}
