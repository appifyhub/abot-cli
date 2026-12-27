package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	shaDarwinAMD64 = "1111111111111111111111111111111111111111111111111111111111111111"
	shaDarwinARM64 = "2222222222222222222222222222222222222222222222222222222222222222"
	shaLinuxAMD64  = "3333333333333333333333333333333333333333333333333333333333333333"
	shaLinuxARM64  = "4444444444444444444444444444444444444444444444444444444444444444"
	shaWinAMD64    = "5555555555555555555555555555555555555555555555555555555555555555"
)

func sampleChecksums(version string) string {
	return strings.Join([]string{
		shaDarwinAMD64 + "  abot_" + version + "_darwin_amd64.tar.gz",
		shaDarwinARM64 + "  abot_" + version + "_darwin_arm64.tar.gz",
		shaLinuxAMD64 + "  abot_" + version + "_linux_amd64.tar.gz",
		shaLinuxARM64 + "  abot_" + version + "_linux_arm64.tar.gz",
		shaWinAMD64 + "  abot_" + version + "_windows_amd64.zip",
	}, "\n") + "\n"
}

func sampleInput() Input {
	return Input{
		Version:  "2.0.0",
		Tag:      "v2.0.0",
		Repo:     "appifyhub/abot-cli",
		Homepage: "https://abot.appifyhub.com",
	}
}

func TestRenderValidFormula(t *testing.T) {
	gotBytes, err := Render(sampleInput(), strings.NewReader(sampleChecksums("2.0.0")))
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}
	got := string(gotBytes)

	wants := []string{
		`class Abot < Formula`,
		`desc "Command-line interface for Abot"`,
		`homepage "https://abot.appifyhub.com"`,
		`version "2.0.0"`,
		`license "OANAT-1.0"`,
		`url "https://github.com/appifyhub/abot-cli/releases/download/v2.0.0/abot_2.0.0_darwin_amd64.tar.gz"`,
		`sha256 "` + shaDarwinAMD64 + `"`,
		`url "https://github.com/appifyhub/abot-cli/releases/download/v2.0.0/abot_2.0.0_darwin_arm64.tar.gz"`,
		`sha256 "` + shaDarwinARM64 + `"`,
		`url "https://github.com/appifyhub/abot-cli/releases/download/v2.0.0/abot_2.0.0_linux_amd64.tar.gz"`,
		`sha256 "` + shaLinuxAMD64 + `"`,
		`url "https://github.com/appifyhub/abot-cli/releases/download/v2.0.0/abot_2.0.0_linux_arm64.tar.gz"`,
		`sha256 "` + shaLinuxARM64 + `"`,
		`bin.install "abot"`,
		`bin.install_symlink "abot" => "@abot"`,
		`system "#{bin}/abot", "--version"`,
	}
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("formula lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "xattr") || strings.Contains(got, "quarantine") {
		t.Errorf("formula must not include quarantine hooks:\n%s", got)
	}
	if strings.Count(got, `bin.install_symlink "abot" => "@abot"`) != 4 {
		t.Errorf("expected 4 install blocks, got:\n%s", got)
	}

	if ruby, err := exec.LookPath("ruby"); err == nil {
		tmp := filepath.Join(t.TempDir(), "abot.rb")
		if err := os.WriteFile(tmp, gotBytes, 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.CommandContext(t.Context(), ruby, "-c", tmp).CombinedOutput(); err != nil {
			t.Fatalf("ruby -c failed: %v\n%s", err, out)
		}
	}
}

func TestRenderSnapshotVersion(t *testing.T) {
	in := sampleInput()
	in.Snapshot = true
	got, err := Render(in, strings.NewReader(sampleChecksums("2.0.0")))
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}
	if !strings.Contains(string(got), `version "2.0.0-snapshot"`) {
		t.Fatalf("snapshot formula missing -snapshot version:\n%s", got)
	}
}

func TestRenderRejectsInvalidInputs(t *testing.T) {
	cases := []struct {
		name      string
		mutate    func(*Input)
		checksums string
		wantErr   string
	}{
		{
			name:      "prerelease version",
			mutate:    func(in *Input) { in.Version = "2.0.0-beta"; in.Tag = "v2.0.0-beta" },
			checksums: sampleChecksums("2.0.0"),
			wantErr:   "invalid release version",
		},
		{
			name:      "prerelease tag",
			mutate:    func(in *Input) { in.Tag = "v2.0.0-beta" },
			checksums: sampleChecksums("2.0.0"),
			wantErr:   "invalid release tag",
		},
		{
			name:      "mismatched tag",
			mutate:    func(in *Input) { in.Tag = "v2.0.1" },
			checksums: sampleChecksums("2.0.0"),
			wantErr:   "invalid release tag",
		},
		{
			name:      "bad repository",
			mutate:    func(in *Input) { in.Repo = "not-a-repo" },
			checksums: sampleChecksums("2.0.0"),
			wantErr:   "invalid repository",
		},
		{
			name:      "http homepage",
			mutate:    func(in *Input) { in.Homepage = "http://abot.appifyhub.com" },
			checksums: sampleChecksums("2.0.0"),
			wantErr:   "invalid homepage",
		},
		{
			name:      "missing unix archive",
			mutate:    func(*Input) {},
			checksums: strings.Replace(sampleChecksums("2.0.0"), shaLinuxARM64+"  abot_2.0.0_linux_arm64.tar.gz\n", "", 1),
			wantErr:   "missing required archive",
		},
		{
			name:      "dev archives instead of production",
			mutate:    func(*Input) {},
			checksums: strings.ReplaceAll(sampleChecksums("2.0.0"), "abot_2.0.0_", "abot-dev_2.0.0_"),
			wantErr:   "missing required archive",
		},
		{
			name:      "duplicate entry",
			mutate:    func(*Input) {},
			checksums: sampleChecksums("2.0.0") + shaDarwinAMD64 + "  abot_2.0.0_darwin_amd64.tar.gz\n",
			wantErr:   "duplicate entry",
		},
		{
			name:      "malformed checksum digest",
			mutate:    func(*Input) {},
			checksums: strings.Replace(sampleChecksums("2.0.0"), shaDarwinAMD64, "not-a-sha", 1),
			wantErr:   "invalid sha256",
		},
		{
			name:      "malformed checksum line",
			mutate:    func(*Input) {},
			checksums: "only-one-column\n",
			wantErr:   "expected '<sha256> <filename>'",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := sampleInput()
			tc.mutate(&in)
			if _, err := Render(in, strings.NewReader(tc.checksums)); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Render() error = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestPublishUpdatesExistingAndSkipsIdentical(t *testing.T) {
	formula := []byte("class Abot < Formula\nend\n")
	oldFormula := []byte("class Abot < Formula\n  version \"1.0.0\"\nend\n")
	const secretToken = "synthetic-tap-token"

	var currentContent []byte
	currentContent = oldFormula
	currentSHA := "old-blob-sha"
	var puts int
	var lastPut contentsPutRequest

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/appifyhub/homebrew-tap/contents/Formula/abot.rb" {
			t.Errorf("unexpected path %q", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+secretToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method {
		case http.MethodGet:
			if r.URL.Query().Get("ref") != "main" {
				t.Errorf("unexpected ref %q", r.URL.Query().Get("ref"))
			}
			_ = json.NewEncoder(w).Encode(contentsGetResponse{
				SHA:      currentSHA,
				Content:  base64.StdEncoding.EncodeToString(currentContent) + "\n",
				Encoding: "base64",
			})
		case http.MethodPut:
			puts++
			if err := json.NewDecoder(r.Body).Decode(&lastPut); err != nil {
				t.Errorf("decode put: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			decoded, err := base64.StdEncoding.DecodeString(lastPut.Content)
			if err != nil {
				t.Errorf("decode base64: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			currentContent = decoded
			currentSHA = "new-blob-sha"
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	cfg := PublishConfig{
		APIBase: srv.URL,
		Token:   secretToken,
		Version: "2.0.0",
	}

	changed, err := Publish(context.Background(), cfg, formula)
	if err != nil || !changed {
		t.Fatalf("first Publish() = %v, %v; want true, nil", changed, err)
	}
	if puts != 1 || lastPut.SHA != "old-blob-sha" || lastPut.Branch != "main" {
		t.Fatalf("unexpected put: count=%d req=%+v", puts, lastPut)
	}
	if lastPut.Author.Name != defaultCommitName || lastPut.Committer.Email != defaultCommitEmail {
		t.Fatalf("unexpected commit actor: %+v / %+v", lastPut.Author, lastPut.Committer)
	}

	// second call with identical content skips PUT cleanly
	changed, err = Publish(context.Background(), cfg, formula)
	if err != nil || changed {
		t.Fatalf("second Publish() = %v, %v; want false, nil", changed, err)
	}
	if puts != 1 {
		t.Fatalf("identical content triggered extra PUT (count=%d)", puts)
	}
}

func TestPublishCreatesWhenMissingAndRejectsPrerelease(t *testing.T) {
	formula := []byte("class Abot < Formula\nend\n")
	var gotSHA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			w.WriteHeader(http.StatusNotFound)
		case http.MethodPut:
			var req contentsPutRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			gotSHA = req.SHA
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	changed, err := Publish(context.Background(), PublishConfig{
		APIBase: srv.URL,
		Token:   "tok",
		Version: "2.0.0",
	}, formula)
	if err != nil || !changed || gotSHA != "" {
		t.Fatalf("create Publish() = %v, %v, sha=%q; want true, nil, empty", changed, err, gotSHA)
	}

	if _, err := Publish(context.Background(), PublishConfig{
		APIBase: srv.URL,
		Token:   "tok",
		Version: "2.0.0-beta",
	}, formula); err == nil {
		t.Fatal("expected prerelease Publish() to fail")
	}
}

func TestRunRejectsPublishWithSnapshotAndDoesNotLeakToken(t *testing.T) {
	const secret = "super-secret-tap-token"
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"--publish", "--snapshot"}, func(string) string { return secret }, &stdout, &stderr)
	if code == 0 {
		t.Fatal("expected --publish --snapshot to fail")
	}
	if strings.Contains(stdout.String()+stderr.String(), secret) {
		t.Fatal("token leaked into CLI output")
	}
}
