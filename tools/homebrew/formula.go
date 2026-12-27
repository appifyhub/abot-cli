package main

import (
	"bufio"
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
	"text/template"
)

const (
	defaultDescription = "Command-line interface for Abot"
	defaultLicense     = "OANAT-1.0"
)

//go:embed abot.rb.tmpl
var formulaTemplateSource string

var (
	formulaTemplate = template.Must(template.New("abot.rb").Parse(formulaTemplateSource))
	semverPattern   = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	repoPattern     = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	sha256Pattern   = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
)

// Input holds the explicit release metadata used to render Formula/abot.rb.
type Input struct {
	Version     string
	Tag         string
	Repo        string
	Homepage    string
	Description string
	License     string
	Snapshot    bool
}

type archiveAsset struct {
	URL    string
	SHA256 string
}

type templateData struct {
	Description string
	Homepage    string
	Version     string
	License     string
	DarwinAMD64 archiveAsset
	DarwinARM64 archiveAsset
	LinuxAMD64  archiveAsset
	LinuxARM64  archiveAsset
}

// Render validates input and checksums, then renders the Ruby formula.
func Render(in Input, checksums io.Reader) ([]byte, error) {
	if !semverPattern.MatchString(in.Version) {
		return nil, fmt.Errorf("invalid release version %q: must be plain MAJOR.MINOR.PATCH (no prerelease suffix)", in.Version)
	}
	wantTag := "v" + in.Version
	if in.Tag != wantTag {
		return nil, fmt.Errorf("invalid release tag %q: must match %q", in.Tag, wantTag)
	}
	if !repoPattern.MatchString(in.Repo) {
		return nil, fmt.Errorf("invalid repository %q: expected owner/repo", in.Repo)
	}
	if err := validateHomepage(in.Homepage); err != nil {
		return nil, err
	}
	desc := in.Description
	if desc == "" {
		desc = defaultDescription
	}
	if err := validateRubyString("description", desc); err != nil {
		return nil, err
	}
	license := in.License
	if license == "" {
		license = defaultLicense
	}
	if err := validateRubyString("license", license); err != nil {
		return nil, err
	}

	sums, err := parseChecksums(checksums)
	if err != nil {
		return nil, err
	}

	asset := func(goos, goarch string) (archiveAsset, error) {
		name := fmt.Sprintf("abot_%s_%s_%s.tar.gz", in.Version, goos, goarch)
		sum, ok := sums[name]
		if !ok {
			return archiveAsset{}, fmt.Errorf("checksums missing required archive %q", name)
		}
		return archiveAsset{
			URL:    fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", in.Repo, in.Tag, name),
			SHA256: sum,
		}, nil
	}

	darwinAMD64, err := asset("darwin", "amd64")
	if err != nil {
		return nil, err
	}
	darwinARM64, err := asset("darwin", "arm64")
	if err != nil {
		return nil, err
	}
	linuxAMD64, err := asset("linux", "amd64")
	if err != nil {
		return nil, err
	}
	linuxARM64, err := asset("linux", "arm64")
	if err != nil {
		return nil, err
	}

	displayVersion := in.Version
	if in.Snapshot {
		displayVersion += "-snapshot"
	}

	var buf bytes.Buffer
	err = formulaTemplate.Execute(&buf, templateData{
		Description: desc,
		Homepage:    in.Homepage,
		Version:     displayVersion,
		License:     license,
		DarwinAMD64: darwinAMD64,
		DarwinARM64: darwinARM64,
		LinuxAMD64:  linuxAMD64,
		LinuxARM64:  linuxARM64,
	})
	if err != nil {
		return nil, fmt.Errorf("render formula template: %w", err)
	}
	return buf.Bytes(), nil
}

func validateHomepage(raw string) error {
	if err := validateRubyString("homepage", raw); err != nil {
		return err
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return fmt.Errorf("invalid homepage %q: must be an https URL", raw)
	}
	return nil
}

func validateRubyString(field, value string) error {
	if value == "" {
		return fmt.Errorf("%s must not be empty", field)
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f || r == '"' || r == '\\' || r == '#' {
			return fmt.Errorf("invalid %s %q: contains unsupported character", field, value)
		}
	}
	return nil
}

func parseChecksums(r io.Reader) (map[string]string, error) {
	if r == nil {
		return nil, errors.New("checksums input is required")
	}
	sums := make(map[string]string)
	scanner := bufio.NewScanner(r)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return nil, fmt.Errorf("checksums line %d: expected '<sha256> <filename>'", lineNo)
		}
		digest, name := fields[0], strings.TrimPrefix(fields[1], "*")
		if !sha256Pattern.MatchString(digest) {
			return nil, fmt.Errorf("checksums line %d: invalid sha256 %q", lineNo, digest)
		}
		if _, dup := sums[name]; dup {
			return nil, fmt.Errorf("checksums line %d: duplicate entry for %q", lineNo, name)
		}
		sums[name] = strings.ToLower(digest)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read checksums: %w", err)
	}
	return sums, nil
}
