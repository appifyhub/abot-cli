package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("homebrew-formula", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		version     = fs.String("version", "", "plain release version (MAJOR.MINOR.PATCH)")
		tag         = fs.String("tag", "", "release tag (vMAJOR.MINOR.PATCH)")
		repo        = fs.String("repo", "", "source GitHub repository (owner/repo)")
		homepage    = fs.String("homepage", "", "product homepage URL")
		description = fs.String("description", defaultDescription, "formula description")
		license     = fs.String("license", defaultLicense, "formula SPDX license")
		checksums   = fs.String("checksums", "", "path to checksums.txt")
		outPath     = fs.String("out", "", "output file path (stdout when omitted)")
		snapshot    = fs.Bool("snapshot", false, "render a -snapshot formula version (never publishes)")
		publish     = fs.Bool("publish", false, "publish Formula/abot.rb to the Homebrew tap via GitHub Contents API")
		tapRepo     = fs.String("tap-repo", defaultTapRepo, "Homebrew tap repository (owner/repo)")
		tapBranch   = fs.String("tap-branch", defaultTapBranch, "Homebrew tap branch")
		apiBase     = fs.String("api-base", defaultAPIBase, "GitHub API base URL")
		formulaFile = fs.String("formula", "", "path to an already generated formula to publish")
	)

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		_, _ = fmt.Fprintln(stderr, "error: unexpected positional arguments")
		return 2
	}
	if *publish && *snapshot {
		_, _ = fmt.Fprintln(stderr, "error: --publish cannot be combined with --snapshot")
		return 2
	}

	var formula []byte
	var err error
	if *publish && *formulaFile != "" {
		formula, err = os.ReadFile(*formulaFile)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: read formula: %v\n", err)
			return 1
		}
	} else {
		formula, err = renderFromFile(Input{
			Version:     *version,
			Tag:         *tag,
			Repo:        *repo,
			Homepage:    *homepage,
			Description: *description,
			License:     *license,
			Snapshot:    *snapshot,
		}, *checksums)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
	}

	if *outPath != "" && *outPath != "-" {
		if err := writeFile(*outPath, formula); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
	} else if !*publish {
		if _, err := stdout.Write(formula); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: write stdout: %v\n", err)
			return 1
		}
	}

	if *publish {
		pubCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		changed, err := Publish(pubCtx, PublishConfig{
			APIBase: *apiBase,
			TapRepo: *tapRepo,
			Branch:  *tapBranch,
			Token:   getenv("CI_TOKEN_ABOT"),
			Version: *version,
		}, formula)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		if changed {
			_, _ = fmt.Fprintf(stdout, "Published %s to %s (%s)\n", formulaTapPath, *tapRepo, *tapBranch)
		} else {
			_, _ = fmt.Fprintf(stdout, "No change: %s in %s (%s) already matches\n", formulaTapPath, *tapRepo, *tapBranch)
		}
	}

	return 0
}

func renderFromFile(in Input, checksumsPath string) ([]byte, error) {
	if checksumsPath == "" {
		return nil, errors.New("--checksums is required")
	}
	f, err := os.Open(checksumsPath)
	if err != nil {
		return nil, fmt.Errorf("open checksums: %w", err)
	}
	defer f.Close()
	return Render(in, f)
}

func writeFile(path string, content []byte) error {
	clean := filepath.Clean(path)
	dir := filepath.Dir(clean)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("open output directory: %w", err)
	}
	defer root.Close()
	if err := root.WriteFile(filepath.Base(clean), content, 0o644); err != nil {
		return fmt.Errorf("write formula: %w", err)
	}
	return nil
}
