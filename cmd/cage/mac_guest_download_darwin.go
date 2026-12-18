//go:build darwin && (amd64 || (arm64 && cgo && !no_vz))

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sylvinus/agent-vm/internal/hostimage"
	"github.com/sylvinus/agent-vm/internal/hostproxy"
)

func prepareMacRestoreMedia(ctx context.Context, media, url, digest string, total int64, out io.Writer) error {
	transport := hostproxy.NewTransport()
	defer transport.CloseIdleConnections()
	return prepareMacRestoreMediaWithTransport(ctx, media, url, digest, total, out, transport)
}

func prepareMacRestoreMediaWithTransport(ctx context.Context, media, url, digest string, total int64, out io.Writer, transport http.RoundTripper) error {
	if info, err := os.Lstat(media); err == nil {
		if !info.Mode().IsRegular() {
			return errors.New("Apple 镜像缓存路径无效")
		}
		return verifyMacRestoreMedia(ctx, media, digest, out)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	partial := media + ".partial"
	client := &http.Client{Transport: transport, Timeout: 2 * time.Hour, CheckRedirect: func(req *http.Request, previous []*http.Request) error {
		if req.URL.Scheme != "https" || req.URL.User != nil || req.URL.Port() != "" || len(previous) >= 5 ||
			(req.URL.Host != "updates.cdn-apple.com" && req.URL.Host != "appldnld.apple.com" && req.URL.Host != "swcdn.apple.com") {
			return errors.New("Apple 镜像重定向无效")
		}
		return nil
	}}
	defer client.CloseIdleConnections()
	report := func() {
		var received int64
		if info, err := os.Stat(partial); err == nil {
			received = info.Size()
		}
		fmt.Fprintf(out, "CAGE_GUEST_BYTES macos download %d %d\n", received, total)
	}
	report()
	done := make(chan error, 1)
	go func() {
		var err error
		for attempt := 0; attempt < 3; attempt++ {
			err = downloadMacRestore(ctx, client, url, partial, total)
			if err == nil || ctx.Err() != nil {
				break
			}
		}
		done <- err
	}()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			report()
		case err := <-done:
			report()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				return err
			}
			if err = verifyMacRestoreMedia(ctx, partial, digest, out); err != nil {
				// Cancellation retains a complete archive for the next attempt.
				if ctx.Err() == nil {
					_ = os.Remove(partial)
				}
				return err
			}
			return os.Rename(partial, media)
		}
	}
}

func downloadMacRestore(ctx context.Context, client *http.Client, address, partial string, total int64) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if !strings.HasPrefix(address, "https://") {
		return errors.New("Apple 镜像必须通过 HTTPS 下载")
	}
	root, err := os.OpenRoot(filepath.Dir(partial))
	if err != nil {
		return err
	}
	defer root.Close()
	file, offset, err := hostimage.OpenPartial(root, filepath.Base(partial))
	if err != nil {
		return err
	}
	defer file.Close()
	if total > 0 && offset > total {
		if err := file.Truncate(0); err != nil {
			return err
		}
		offset = 0
	}
	if total > 0 && offset == total {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept-Encoding", "identity")
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		offset = 0
		if err := file.Truncate(0); err != nil {
			return err
		}
	case http.StatusPartialContent:
		total, err = hostimage.ResumeSize(resp, offset, total)
		if err != nil {
			return err
		}
	default:
		return fmt.Errorf("Apple 镜像下载返回 HTTP %d", resp.StatusCode)
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	// Retain the old curl path's protection against a stalled image stream.
	watchdog := time.AfterFunc(90*time.Second, cancel)
	defer watchdog.Stop()
	limit := total
	if limit <= 0 {
		limit = 64 << 30
	}
	count, err := io.Copy(file, io.LimitReader(restoreDownloadReader{reader: resp.Body, watchdog: watchdog}, limit-offset+1))
	if err != nil {
		return err
	}
	if count == 0 || count+offset > limit || total > 0 && count+offset != total {
		return errors.New("Apple 镜像下载大小不匹配")
	}
	return nil
}

type restoreDownloadReader struct {
	reader   io.Reader
	watchdog *time.Timer
}

func (r restoreDownloadReader) Read(buffer []byte) (int, error) {
	n, err := r.reader.Read(buffer)
	if n > 0 {
		r.watchdog.Reset(90 * time.Second)
	}
	return n, err
}

func verifyMacRestoreMedia(ctx context.Context, media, digest string, out io.Writer) error {
	file, err := os.Open(media)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	var received int64
	report := func() { fmt.Fprintf(out, "CAGE_GUEST_BYTES macos verify %d %d\n", received, info.Size()) }
	report()
	hash := sha256.New()
	buffer := make([]byte, 4<<20)
	last := time.Now()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := file.Read(buffer)
		_, _ = hash.Write(buffer[:n])
		received += int64(n)
		if time.Since(last) >= time.Second || readErr == io.EOF {
			report()
			last = time.Now()
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	current, err := os.Lstat(media)
	if err != nil || !os.SameFile(info, current) || info.Size() != current.Size() || !info.ModTime().Equal(current.ModTime()) {
		return errors.New("校验期间 Apple 镜像发生变化")
	}
	if !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), digest) {
		return errors.New("Apple 下载校验失败，请重试。")
	}
	return nil
}
