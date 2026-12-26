package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const (
	defaultAPIBase     = "https://api.github.com"
	defaultTapRepo     = "appifyhub/homebrew-tap"
	defaultTapBranch   = "main"
	formulaTapPath     = "Formula/abot.rb"
	defaultCommitName  = "the-agent-abot"
	defaultCommitEmail = "the-agent-abot@users.noreply.github.com"
)

// PublishConfig describes the target GitHub Contents API update for Formula/abot.rb.
type PublishConfig struct {
	APIBase     string
	TapRepo     string
	Branch      string
	Token       string
	CommitName  string
	CommitEmail string
	Version     string
	HTTPClient  *http.Client
}

type contentsGetResponse struct {
	SHA      string `json:"sha"`
	Content  string `json:"content"`
	Encoding string `json:"encoding"`
}

type commitActor struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type contentsPutRequest struct {
	Message   string      `json:"message"`
	Content   string      `json:"content"`
	Branch    string      `json:"branch"`
	SHA       string      `json:"sha,omitempty"`
	Committer commitActor `json:"committer"`
	Author    commitActor `json:"author"`
}

// Publish updates Formula/abot.rb in the Homebrew tap via GitHub's Contents API.
// It returns true when a commit was written and false when the remote file already matched.
func Publish(ctx context.Context, cfg PublishConfig, formula []byte) (bool, error) {
	if cfg.Token == "" {
		return false, errors.New("tap token is required for publishing")
	}
	if !semverPattern.MatchString(cfg.Version) {
		return false, fmt.Errorf("refusing to publish non-release version %q", cfg.Version)
	}
	apiBase := strings.TrimRight(cfg.APIBase, "/")
	if apiBase == "" {
		apiBase = defaultAPIBase
	}
	tapRepo := cfg.TapRepo
	if tapRepo == "" {
		tapRepo = defaultTapRepo
	}
	if !repoPattern.MatchString(tapRepo) {
		return false, fmt.Errorf("invalid tap repository %q: expected owner/repo", tapRepo)
	}
	branch := cfg.Branch
	if branch == "" {
		branch = defaultTapBranch
	}
	commitName := cfg.CommitName
	if commitName == "" {
		commitName = defaultCommitName
	}
	commitEmail := cfg.CommitEmail
	if commitEmail == "" {
		commitEmail = defaultCommitEmail
	}
	client := cfg.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}

	endpoint := fmt.Sprintf("%s/repos/%s/contents/%s", apiBase, tapRepo, formulaTapPath)
	existingSHA, existingContent, found, err := fetchExisting(ctx, client, endpoint, branch, cfg.Token)
	if err != nil {
		return false, err
	}
	if found && bytes.Equal(existingContent, formula) {
		return false, nil
	}

	actor := commitActor{Name: commitName, Email: commitEmail}
	payload, err := json.Marshal(contentsPutRequest{
		Message:   fmt.Sprintf("Brew formula update for abot version v%s", cfg.Version),
		Content:   base64.StdEncoding.EncodeToString(formula),
		Branch:    branch,
		SHA:       existingSHA,
		Committer: actor,
		Author:    actor,
	})
	if err != nil {
		return false, fmt.Errorf("encode publish request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint, bytes.NewReader(payload))
	if err != nil {
		return false, fmt.Errorf("build publish request: %w", err)
	}
	setGitHubHeaders(req, cfg.Token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return false, fmt.Errorf("publish formula: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return false, fmt.Errorf("publish formula failed (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return true, nil
}

func fetchExisting(ctx context.Context, client *http.Client, endpoint, branch, token string) (sha string, content []byte, found bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?ref="+branch, nil)
	if err != nil {
		return "", nil, false, fmt.Errorf("build fetch request: %w", err)
	}
	setGitHubHeaders(req, token)

	resp, err := client.Do(req)
	if err != nil {
		return "", nil, false, fmt.Errorf("fetch existing formula: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return "", nil, false, nil
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", nil, false, fmt.Errorf("fetch existing formula failed (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var existing contentsGetResponse
	if err := json.NewDecoder(resp.Body).Decode(&existing); err != nil {
		return "", nil, false, fmt.Errorf("decode existing formula response: %w", err)
	}
	if existing.SHA == "" {
		return "", nil, false, errors.New("existing formula response missing sha")
	}
	if existing.Encoding == "base64" {
		cleaned := strings.ReplaceAll(existing.Content, "\n", "")
		decoded, err := base64.StdEncoding.DecodeString(cleaned)
		if err != nil {
			return "", nil, false, fmt.Errorf("decode existing formula content: %w", err)
		}
		return existing.SHA, decoded, true, nil
	}
	return existing.SHA, nil, true, nil
}

func setGitHubHeaders(req *http.Request, token string) {
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
}
