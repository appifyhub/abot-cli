package config_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/appifyhub/agent-cli/internal/config"
)

func TestAPIURLPrecedence(t *testing.T) {
	const buildDefault = "http://localhost"
	for _, c := range []struct {
		name   string
		env    map[string]string
		file   config.File
		build  string
		want   string
		wanted error
	}{
		{"environment wins", map[string]string{config.EnvAPIURL: "https://b.test"}, config.File{APIURL: "https://a.test"}, buildDefault, "https://b.test", nil},
		{"config beats build default", nil, config.File{APIURL: "https://a.test"}, buildDefault, "https://a.test", nil},
		{"build default", nil, config.File{}, buildDefault, buildDefault, nil},
		{"empty variable counts as unset", map[string]string{config.EnvAPIURL: ""}, config.File{APIURL: "https://a.test"}, buildDefault, "https://a.test", nil},
		{"trailing slash is ignored", map[string]string{config.EnvAPIURL: "https://a.test/"}, config.File{}, buildDefault, "https://a.test", nil},
		{"trailing slashes in the config", nil, config.File{APIURL: "https://a.test/base//"}, buildDefault, "https://a.test/base", nil},
		{"trailing slash in the build default", nil, config.File{}, "https://abot.example.test/", "https://abot.example.test", nil},
		{"nothing anywhere", nil, config.File{}, "", "", config.ErrNoAPIURL},
	} {
		got, err := config.APIURL(envOf(c.env), c.file, c.build)
		if got != c.want || !errors.Is(err, c.wanted) {
			t.Errorf("%s: got %q, %v; want %q, %v", c.name, got, err, c.want, c.wanted)
		}
	}
}

func TestAPIURLDoesNotValidate(t *testing.T) {
	got, err := config.APIURL(envOf(map[string]string{config.EnvAPIURL: "http://abot.example.test"}), config.File{}, "http://localhost")
	if err != nil || got != "http://abot.example.test" {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestValidateAPIURLAccepts(t *testing.T) {
	for _, raw := range []string{
		"https://abot.example.test",
		"https://abot.example.test:8443/base",
		"http://localhost",
		"http://LOCALHOST:3000",
		"http://127.0.0.1:8080",
		"http://127.0.0.2",
		"http://[::1]:8080",
	} {
		if err := config.ValidateAPIURL(raw); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

func TestValidateAPIURLRejects(t *testing.T) {
	for _, c := range []struct {
		raw     string
		problem config.URLProblem
		shown   string
	}{
		{"http://abot.example.test", config.URLInsecure, "http://abot.example.test"},
		{"http://127.0.0.1.evil.test", config.URLInsecure, "http://127.0.0.1.evil.test"},
		{"http://localhost.evil.test", config.URLInsecure, "http://localhost.evil.test"},
		{"ftp://abot.example.test", config.URLInsecure, "ftp://abot.example.test"},
		{"https://user:secret@abot.example.test", config.URLCredentials, "https://abot.example.test"},
		{"https://user@abot.example.test/path", config.URLCredentials, "https://abot.example.test/path"},
		{"http://user:secret@localhost", config.URLCredentials, "http://localhost"},
		{"https://abot.example.test?x=1", config.URLQueryOrFragment, "https://abot.example.test?x=1"},
		{"https://abot.example.test/#top", config.URLQueryOrFragment, "https://abot.example.test/#top"},
		{"https://abot.example.test/#", config.URLQueryOrFragment, "https://abot.example.test/#"},
		{"https://abot.example.test?", config.URLQueryOrFragment, "https://abot.example.test?"},
		{"abot.example.test", config.URLMalformed, "abot.example.test"},
		{"https://", config.URLMalformed, "https://"},
		{"", config.URLMalformed, ""},
		{"https://user:secret@abot.example.test:port", config.URLMalformed, "https://abot.example.test:port"},
	} {
		err := config.ValidateAPIURL(c.raw)
		var urlErr *config.InvalidURLError
		if !errors.As(err, &urlErr) {
			t.Errorf("%q: got %v, want *InvalidURLError", c.raw, err)
			continue
		}
		if urlErr.Problem != c.problem || urlErr.URL != c.shown {
			t.Errorf("%q: problem %v, URL %q; want %v, %q", c.raw, urlErr.Problem, urlErr.URL, c.problem, c.shown)
		}
		if strings.Contains(err.Error(), "secret") || strings.Contains(urlErr.URL, "secret") {
			t.Errorf("%q: the error echoes the password: %v", c.raw, err)
		}
	}
}
