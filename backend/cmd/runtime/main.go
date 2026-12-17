package main

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/domainry/praxis-monitoring/internal/composition"
)

func main() {
	if handled, err := runHelperArgs(os.Args[1:]); handled {
		if err != nil {
			_, _ = fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if filepath.Base(os.Args[0]) == "praxis-prometheus-scraper" {
		if err := composition.RunPrometheusScraperFromEnvironment(); err != nil {
			slog.Error("praxis-prometheus-scraper stopped", "code", "scraper_failed")
			os.Exit(1)
		}
		return
	}
	options, err := composition.LoadOptions()
	if err == nil {
		err = composition.Run(options)
	}
	if err != nil {
		slog.Error("praxis-monitoring stopped", "code", "service_failed", "reason", err.Error())
		os.Exit(1)
	}
}

func runHelperArgs(args []string) (bool, error) {
	if len(args) == 0 {
		return false, nil
	}
	switch args[0] {
	case "--healthcheck":
		if len(args) != 2 {
			return true, errors.New("usage: --healthcheck <url>")
		}
		return true, runHealthcheck(args[1])
	case "--check-nonempty":
		return true, checkNonEmptyFiles(args[1:])
	case "--prepare-file", "--prepare-dir":
		if len(args)%2 != 0 {
			return true, errors.New("expected flag value pairs for prepare arguments")
		}
		for i := 0; i < len(args); i += 2 {
			switch args[i] {
			case "--prepare-file":
				if err := prepareFileSpec(args[i+1]); err != nil {
					return true, err
				}
			case "--prepare-dir":
				if err := prepareDirSpec(args[i+1]); err != nil {
					return true, err
				}
			default:
				return true, fmt.Errorf("unexpected prepare flag: %s", args[i])
			}
		}
		return true, nil
	default:
		return false, nil
	}
}

func runHealthcheck(target string) error {
	parsed, err := url.Parse(target)
	if err != nil || parsed.Scheme != "http" || parsed.Opaque != "" || parsed.User != nil {
		return errors.New("invalid healthcheck url")
	}
	switch parsed.Hostname() {
	case "127.0.0.1", "localhost":
	default:
		return errors.New("healthcheck host must be loopback")
	}
	client := &http.Client{
		Timeout: 2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	response, err := client.Get(parsed.String())
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusNoContent {
		return fmt.Errorf("unexpected healthcheck status: %d", response.StatusCode)
	}
	return nil
}

func parseOctalMode(raw string) (os.FileMode, error) {
	if raw == "" {
		return 0, errors.New("empty file mode")
	}
	parsed, err := strconv.ParseUint(raw, 8, 32)
	if err != nil || parsed > 0o777 {
		return 0, fmt.Errorf("invalid octal mode %q", raw)
	}
	return os.FileMode(parsed), nil
}

func parseOwnerPair(uidRaw, gidRaw string) (int, int, error) {
	uid, err := strconv.Atoi(uidRaw)
	if err != nil || uid < 0 {
		return 0, 0, fmt.Errorf("invalid uid %q", uidRaw)
	}
	gid, err := strconv.Atoi(gidRaw)
	if err != nil || gid < 0 {
		return 0, 0, fmt.Errorf("invalid gid %q", gidRaw)
	}
	return uid, gid, nil
}

func prepareFileSpec(spec string) error {
	parts := strings.Split(spec, ":")
	if len(parts) != 3 && len(parts) != 5 {
		return fmt.Errorf("invalid --prepare-file spec %q", spec)
	}
	src, dst := parts[0], parts[1]
	if !filepath.IsAbs(src) || !filepath.IsAbs(dst) {
		return fmt.Errorf("--prepare-file paths must be absolute: %q", spec)
	}
	mode, err := parseOctalMode(parts[2])
	if err != nil {
		return err
	}
	hasOwner := len(parts) == 5
	var uid, gid int
	if hasOwner {
		uid, gid, err = parseOwnerPair(parts[3], parts[4])
		if err != nil {
			return err
		}
	}
	source, err := os.Open(src)
	if err != nil {
		return err
	}
	defer source.Close()
	tempFile, err := os.CreateTemp(filepath.Dir(dst), ".prepare-*")
	if err != nil {
		return err
	}
	tempPath := tempFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tempPath)
		}
	}()
	if _, err := io.Copy(tempFile, source); err != nil {
		_ = tempFile.Close()
		return err
	}
	if err := tempFile.Chmod(mode); err != nil {
		_ = tempFile.Close()
		return err
	}
	if hasOwner {
		if err := tempFile.Chown(uid, gid); err != nil {
			_ = tempFile.Close()
			return err
		}
	}
	if err := tempFile.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempPath, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func prepareDirSpec(spec string) error {
	parts := strings.Split(spec, ":")
	if len(parts) != 2 && len(parts) != 4 {
		return fmt.Errorf("invalid --prepare-dir spec %q", spec)
	}
	dir := parts[0]
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("--prepare-dir path must be absolute: %q", spec)
	}
	mode, err := parseOctalMode(parts[1])
	if err != nil {
		return err
	}
	hasOwner := len(parts) == 4
	var uid, gid int
	if hasOwner {
		uid, gid, err = parseOwnerPair(parts[2], parts[3])
		if err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dir, mode); err != nil {
		return err
	}
	if err := os.Chmod(dir, mode); err != nil {
		return err
	}
	if hasOwner {
		if err := os.Chown(dir, uid, gid); err != nil {
			return err
		}
	}
	return nil
}

func checkNonEmptyFiles(paths []string) error {
	if len(paths) == 0 {
		return errors.New("--check-nonempty requires at least one file")
	}
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf("file is missing or empty: %s", path)
		}
	}
	return nil
}
