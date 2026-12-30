package main

import (
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// hideServer replaces in the text of an error what says how to reach a server: its host and
// password, known from url, and the addresses, users and databases that the messages of pgx and
// of PostgreSQL name. The cause stays. The text may be the output of another process, so it is
// read as text.
func hideServer(text, url string) string {
	// An empty or unreadable url leaves the patterns below.
	if config, err := pgconn.ParseConfig(url); err == nil && url != "" {
		if config.Password != "" {
			text = strings.ReplaceAll(text, config.Password, "<password>")
		}
		hosts := []string{config.Host}
		for _, f := range config.Fallbacks {
			hosts = append(hosts, f.Host)
		}
		for _, host := range hosts {
			text = regexp.MustCompile(`\b`+regexp.QuoteMeta(host)+`\b`).ReplaceAllLiteralString(text, "<host>")
		}
	}
	for _, p := range []struct{ pattern, with string }{
		{"cannot parse `[^`]*`", "cannot parse `<url>`"},
		{"user=[^`]* database=[^`]*`", "user=<user> database=<database>`"},
		{`\b(user|role|database|host) "[^"]*"`, `$1 "<hidden>"`},
		{`\[[0-9a-fA-F]*:[0-9a-fA-F:.]*(%\w+)?\](:\d+)?`, "<address>"},
		{`\b\d{1,3}(\.\d{1,3}){3}\b(:\d+)?`, "<address>"},
		{`<address> \([^)\s]*\)`, "<address>"},
		{`\blookup [^\s:]+`, "lookup <host>"},
	} {
		text = regexp.MustCompile(p.pattern).ReplaceAllString(text, p.with)
	}
	return text
}

// hiddenError is an error whose text does not say how to reach the server of url.
type hiddenError struct {
	err error
	url string
}

func (e hiddenError) Error() string { return hideServer(e.err.Error(), e.url) }

func (e hiddenError) Unwrap() error { return e.err }

func hideError(err error, url string) error {
	if err == nil {
		return nil
	}
	return hiddenError{err: err, url: url}
}
