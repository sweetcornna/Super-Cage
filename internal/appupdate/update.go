// Package appupdate checks and downloads releases using host networking first,
// with the selected managed egress as a fallback for connection failures.
// Signature verification and application replacement belong to the native app.
package appupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/sylvinus/agent-vm/internal/appupdate/catalog"
	"github.com/sylvinus/agent-vm/internal/appupdate/policy"
	"github.com/sylvinus/agent-vm/internal/cage"
	"github.com/sylvinus/agent-vm/internal/diagnostics"
	"github.com/sylvinus/agent-vm/internal/host"
	"github.com/sylvinus/agent-vm/internal/managedproxy"
	"github.com/sylvinus/agent-vm/internal/usererror"
	"github.com/sylvinus/agent-vm/internal/version"
)

const repository = catalog.Repository
const releasesURL = catalog.ReleasesURL
const maxArchive = catalog.MaxArchive
const metadataTimeout = 2 * time.Minute

var (
	downloadAttempts = 6
	downloadStall    = 60 * time.Second
	downloadBackoff  = 3 * time.Second
)

const maxMetadata = 4 << 20

type asset = catalog.Asset
type release = catalog.Release
type candidate = catalog.Candidate

// State is one line of the native launcher's private update process protocol.
// ArchivePath is returned only to the native launcher, never as a download URL.
type State struct {
	Phase          string `json:"phase"`
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion,omitempty"`
	ReceivedBytes  int64  `json:"receivedBytes,omitempty"`
	TotalBytes     int64  `json:"totalBytes,omitempty"`
	Message        string `json:"message,omitempty"`
	Retryable      bool   `json:"retryable,omitempty"`
	RetryAt        string `json:"retryAt"`
	ArchivePath    string `json:"archivePath,omitempty"`
	SHA256         string `json:"sha256,omitempty"`
	// Code classifies a failure for an unattended attempt: "transient"
	// (worth another try later), "verification" (the files do not match
	// their published size or digests), "changed" (not the release the
	// request named) or "too_new" (younger than the unattended age).
	Code string `json:"code,omitempty"`
}

// integrityError marks published files that contradict their own metadata.
type integrityError struct{ error }

func (e *integrityError) Unwrap() error { return e.error }

// unattendedRefusal ends an unattended download before it starts.
type unattendedRefusal struct{ code, message string }

func (e *unattendedRefusal) Error() string { return e.message }

// unattendedRelease checks, just before an unattended download, that the
// release found now is the one the request named and that it is old enough
// by the same rule the workbench applied: the files downloaded are the files
// that were judged.
func unattendedRelease(c candidate, release string, now time.Time) error {
	if c.Release != release {
		return &unattendedRefusal{"changed", "发行内容在自动升级请求之后有变化，等待下一次检查"}
	}
	if !policy.OldEnough(c.ChangedAt, now) {
		return &unattendedRefusal{"too_new", "发行内容更新未满 24 小时，稍后再自动升级"}
	}
	return nil
}

// releaseKeyPattern is catalog.Release.Key's form.
var releaseKeyPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

type proxyUnavailableError struct{ message string }

func (e *proxyUnavailableError) Error() string { return e.message }

// Run only accepts fixed operations. URLs and destinations come from the
// verified repository response and the current private profile.
func Run(configPath string, args []string, output io.Writer) int {
	enc := json.NewEncoder(output)
	state := State{CurrentVersion: version.Version}
	emit := func() { _ = enc.Encode(state) }
	fail := func(err error) int {
		var unavailable *proxyUnavailableError
		if len(args) == 1 && args[0] == "check" && errors.As(err, &unavailable) {
			state.Phase, state.Message, state.Retryable = "waiting", err.Error(), true
			emit()
			return 0
		}
		_ = diagnostics.New(filepath.Dir(configPath)).Record("warn", "app-update", fmt.Sprintf("%v; cause=%v", err, errors.Unwrap(err)))
		state.fail(err)
		emit()
		return 1
	}
	// An unattended download names the release it was asked for:
	// download --release KEY.
	var release string
	if len(args) == 3 && args[0] == "download" && args[1] == "--release" && releaseKeyPattern.MatchString(args[2]) {
		release, args = args[2], args[:1]
	}
	if len(args) != 1 || (args[0] != "check" && args[0] != "download") {
		return fail(errors.New("更新操作无效"))
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	client := updateClient(configPath)
	defer client.CloseIdleConnections()
	state.Phase, state.Message = "checking", "正在检查更新"
	emit()
	metadata, finished := context.WithTimeout(ctx, metadataTimeout)
	defer finished()
	c, releases, err := findRelease(metadata, client, version.Version)
	if err != nil {
		return fail(err)
	}
	if c == nil {
		// A newer release without a package this platform may install in
		// place is a manual update, never "already current".
		if newer := available(nil, releases, version.Version, runtime.GOOS, runtime.GOARCH); newer != nil {
			state.Phase, state.LatestVersion, state.Message = "manual", newer.Version, newer.Reason
			emit()
			return 0
		}
		state.Phase, state.Message = "current", "已是当前更新通道的最新版本"
		emit()
		return 0
	}
	state.LatestVersion = c.Version
	if args[0] == "check" {
		state.Phase, state.Message = "available", "发现新版本，可下载更新"
		emit()
		return 0
	}
	if runtime.GOOS == "linux" {
		return fail(errors.New("Linux 版本使用系统安装包更新，请从发布页面下载新版 .deb"))
	}
	if release != "" {
		if err = unattendedRelease(*c, release, time.Now()); err != nil {
			return fail(err)
		}
	}
	digest, err := releaseDigest(metadata, client, *c)
	if err != nil {
		return fail(err)
	}
	directory := filepath.Join(filepath.Dir(configPath), "updates")
	if err = host.EnsurePrivateDir(directory); err != nil {
		return fail(errors.New("无法创建私有更新目录"))
	}
	if st, e := os.Lstat(directory); e != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return fail(errors.New("更新目录必须是私有普通目录"))
	}

	// One stable task directory lets an interrupted transfer continue after a
	// retry or an App restart. The native App removes it after verification.
	job := filepath.Join(directory, "download-resume")
	if err = host.EnsurePrivateDir(job); err != nil {
		return fail(errors.New("无法创建更新下载任务"))
	}
	if st, e := os.Lstat(job); e != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return fail(errors.New("更新下载任务必须是私有普通目录"))
	}
	localName := "Cage.dmg"
	if runtime.GOOS == "windows" {
		localName = "Cage-setup.exe"
	}
	archive := filepath.Join(job, localName)
	state.Phase, state.Message, state.TotalBytes = "downloading", "正在下载更新", c.Archive.Size
	emit()
	err = download(ctx, client, c.Archive, digest, archive, func(n int64) {
		state.ReceivedBytes, state.Message = n, "正在下载更新"
		emit()
	}, func() {
		state.Message = "连接中断，正在从已下载的位置继续"
		emit()
	})
	if err != nil {
		return fail(err)
	}
	state.Phase, state.Message, state.ArchivePath, state.SHA256 = "downloaded", "下载摘要已校验，正在验证应用", archive, digest
	emit()
	return 0
}

func managedClient(ctx context.Context, configPath string) (*http.Client, error) {
	cfg, err := cage.Load(configPath)
	if err != nil {
		return nil, errors.New("Super Cage 所选代理尚未配置")
	}
	profile := filepath.Dir(configPath)
	p, err := managedproxy.Applied(profile, cfg.ProxyURL, cfg.ProxyRevision)
	if err != nil {
		return nil, &proxyUnavailableError{"Super Cage 所选代理尚未应用"}
	}
	if !managedproxy.Running(ctx, profile, p) {
		return nil, &proxyUnavailableError{"Super Cage 所选代理未运行"}
	}
	egress, err := cage.NewEgress(cfg)
	if err != nil {
		return nil, errors.New("更新代理配置无效")
	}
	return updateHTTPClient(&http.Transport{Proxy: nil, DialContext: egress.DialContext, ForceAttemptHTTP2: true, TLSHandshakeTimeout: 15 * time.Second, ResponseHeaderTimeout: 30 * time.Second, IdleConnTimeout: 10 * time.Second}), nil
}

func allowedURL(u *url.URL, redirect bool) bool {
	if u == nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	switch u.Hostname() {
	case "api.github.com":
		path := strings.TrimPrefix(u.Path, "/repos/"+repository+"/")
		if path == u.Path {
			return false
		}
		if path == "releases" || path == "commits/main" {
			return true
		}
		if comparison, ok := strings.CutPrefix(path, "compare/"); ok {
			base, head, found := strings.Cut(comparison, "...")
			return found && validCommit(base) && validCommit(head)
		}
		return false
	case "github.com":
		return strings.HasPrefix(u.Path, "/"+repository+"/releases/download/") && path.Clean(u.Path) == u.Path && !strings.ContainsAny(u.Path, `\`) && u.RawPath == ""
	case "release-assets.githubusercontent.com", "objects.githubusercontent.com":
		return redirect
	}
	return false
}

// transientError marks failures that a later attempt can continue from.
type transientError struct{ error }

func (e *transientError) Unwrap() error { return e.error }

func request(ctx context.Context, client *http.Client, raw string) (*http.Response, error) {
	return requestFrom(ctx, client, raw, 0)
}

// requestFrom asks for the bytes after offset. A source that ignores the range
// answers 200 with the whole file, which the caller must handle.
func requestFrom(ctx context.Context, client *http.Client, raw string, offset int64) (*http.Response, error) {
	u, err := url.Parse(raw)
	if err != nil || !allowedURL(u, false) {
		return nil, errors.New("更新地址不属于 Super Cage 的受信发布源")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", raw, nil)
	if err != nil {
		return nil, errors.New("更新请求无效")
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if u.Hostname() == "api.github.com" {
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, errors.New("更新下载已取消")
		}
		var unavailable *networkUnavailableError
		if errors.As(err, &unavailable) {
			return nil, &transientError{unavailable}
		}
		return nil, &transientError{usererror.Wrap("连接应用更新源", errors.Join(ctx.Err(), err), "请检查主机网络与系统代理；主机连接失败时还会尝试 Super Cage 所选代理。恢复网络后可重新检测更新。")}
	}
	if resp.StatusCode != http.StatusOK && !(offset > 0 && resp.StatusCode == http.StatusPartialContent) {
		resp.Body.Close()
		switch resp.StatusCode {
		case 404:
			if strings.Contains(u.Path, "/compare/") {
				return nil, errors.New("当前构建提交未被源码仓库收录，无法核对提交关系")
			}
			return nil, errors.New("更新源找不到请求的版本或安装包（HTTP 404）。请稍后检查更新；需要手动安装时，请核对 Super Cage 发布页面中的对应平台文件。")
		case 403, 429:
			return nil, updateSourceError(resp, time.Now())
		default:
			err := fmt.Errorf("更新源返回 HTTP %d，请稍后重试", resp.StatusCode)
			if resp.StatusCode >= 500 {
				return nil, &transientError{err}
			}
			return nil, err
		}
	}
	return resp, nil
}

func limitedBody(resp *http.Response, limit int64) ([]byte, error) {
	defer resp.Body.Close()
	if resp.ContentLength > limit {
		return nil, errors.New("更新信息超过允许大小")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, errors.New("更新信息下载中断或超过允许大小")
	}
	return b, nil
}

func findRelease(ctx context.Context, client *http.Client, current string) (*candidate, []release, error) {
	resp, err := request(ctx, client, releasesURL)
	if err != nil {
		return nil, nil, err
	}
	b, err := limitedBody(resp, maxMetadata)
	if err != nil {
		return nil, nil, err
	}
	var releases []release
	if json.Unmarshal(b, &releases) != nil {
		return nil, nil, errors.New("更新源返回了无效的版本信息")
	}
	c, err := catalog.Select(releases, current, runtime.GOOS, runtime.GOARCH)
	return c, releases, err
}

// Available is what one release check learned, for callers inside the
// workbench. Installable is true only for a release Select accepts here.
type Available struct {
	Version     string
	PublishedAt string
	// ChangedAt and Release are the catalog's; set when Installable.
	ChangedAt   string
	Release     string
	Installable bool
	Reason      string
}

// CheckLatest makes the same single request as "cage app-update check" and
// downloads nothing. It returns nil when no newer release is on the channel.
func CheckLatest(ctx context.Context, configPath string) (*Available, error) {
	client := updateClient(configPath)
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()
	c, releases, err := findRelease(ctx, client, version.Version)
	if err != nil {
		return nil, err
	}
	return available(c, releases, version.Version, runtime.GOOS, runtime.GOARCH), nil
}

func available(c *candidate, releases []release, current, goos, goarch string) *Available {
	if c != nil {
		return &Available{Version: c.Version, PublishedAt: c.PublishedAt, ChangedAt: c.ChangedAt, Release: c.Release, Installable: true}
	}
	newer, err := catalog.Latest(releases, current, goos, goarch)
	if err != nil || newer == nil {
		return nil
	}
	return &Available{Version: newer.Version, PublishedAt: newer.PublishedAt, Reason: newer.Reason}
}

func releaseDigest(ctx context.Context, client *http.Client, c candidate) (string, error) {
	if c.Checksums.URL == "" {
		return c.SHA256(nil)
	}
	u, err := url.Parse(c.Checksums.URL)
	if err != nil || u.Hostname() != "github.com" || !strings.HasPrefix(u.Path, "/"+repository+"/releases/download/v"+c.Version+"/") {
		return "", &integrityError{errors.New("校验清单不属于同一发行版本")}
	}
	resp, err := request(ctx, client, c.Checksums.URL)
	if err != nil {
		return "", err
	}
	b, err := limitedBody(resp, 64<<10)
	if err != nil {
		return "", err
	}
	digest, err := c.SHA256(b)
	if err != nil {
		return "", &integrityError{err}
	}
	return digest, nil
}

// download continues a partial file of the same digest and retries dropped
// connections from the bytes already stored. Only a complete file whose size
// and SHA-256 match is moved to path.
func download(ctx context.Context, client *http.Client, a asset, digest, path string, progress func(int64), retrying func()) error {
	if a.Size <= 0 || a.Size > maxArchive {
		return errors.New("发行包大小无效或超过 2 GiB")
	}
	if _, err := catalog.DigestValue("sha256:" + digest); err != nil {
		return err
	}
	partial := path + "." + digest[:16] + ".part"
	dir, prefix, current := filepath.Dir(path), filepath.Base(path)+".", filepath.Base(partial)
	if entries, err := os.ReadDir(dir); err == nil {
		for _, entry := range entries {
			name := entry.Name()
			id, ok := strings.CutPrefix(name, prefix)
			if !ok || !entry.Type().IsRegular() || name == current {
				continue
			}
			id, ok = strings.CutSuffix(id, ".part")
			if ok && len(id) == 16 {
				if _, err := hex.DecodeString(id); err == nil {
					_ = os.Remove(filepath.Join(dir, name))
				}
			}
		}
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return errors.New("上一次下载的安装包仍在使用，请稍后重试")
	}
	hash := sha256.New()
	var f *os.File
	var offset int64
	if st, err := os.Lstat(partial); err == nil && st.Mode().IsRegular() && st.Size() <= a.Size {
		if f, err = os.OpenFile(partial, os.O_RDWR, 0600); err == nil {
			opened, statErr := f.Stat()
			same := statErr == nil && os.SameFile(st, opened)
			if same {
				offset, err = io.Copy(hash, io.LimitReader(f, st.Size()+1))
			}
			if !same || err != nil || offset != st.Size() {
				f.Close()
				f = nil
			}
		}
	}
	if f == nil {
		_ = os.Remove(partial)
		var err error
		if f, err = os.OpenFile(partial, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600); err != nil {
			return errors.New("无法创建私有更新文件")
		}
		offset = 0
		hash.Reset()
	}
	discard := false
	defer func() {
		f.Close()
		if discard {
			os.Remove(partial)
		}
	}()
	if err := host.ProtectFile(partial); err != nil {
		discard = true
		return errors.New("无法保护更新文件")
	}
	restart := func() error {
		offset = 0
		hash.Reset()
		if err := f.Truncate(0); err != nil {
			return err
		}
		_, err := f.Seek(0, io.SeekStart)
		return err
	}
	if offset > 0 {
		progress(offset)
	}
	var last error
	for attempt := 0; offset < a.Size; attempt++ {
		if attempt >= downloadAttempts {
			return last
		}
		if attempt > 0 {
			retrying()
			select {
			case <-ctx.Done():
				return errors.New("更新下载已取消")
			case <-time.After(downloadBackoff):
			}
		}
		// The watchdog bounds silence, not the transfer: a slow but moving
		// download may take as long as it needs.
		attemptCtx, cancel := context.WithCancel(ctx)
		watchdog := time.AfterFunc(downloadStall, cancel)
		resp, err := requestFrom(attemptCtx, client, a.URL, offset)
		if err == nil {
			expected := a.Size
			if resp.StatusCode == http.StatusPartialContent {
				expected = a.Size - offset
				ranges := resp.Header.Values("Content-Range")
				if len(ranges) != 1 || ranges[0] != fmt.Sprintf("bytes %d-%d/%d", offset, a.Size-1, a.Size) {
					err = &integrityError{errors.New("更新源返回了错误的续传位置")}
				}
			} else if offset > 0 {
				err = restart()
			}
			if err == nil && resp.ContentLength > 0 && resp.ContentLength != expected {
				err = &integrityError{errors.New("发行包大小与发布信息不一致")}
			}
			if err != nil {
				resp.Body.Close()
				watchdog.Stop()
				cancel()
				discard = true
				return err
			}
			w := &progressWriter{writer: io.MultiWriter(f, hash), total: offset, notify: func(n int64) {
				watchdog.Reset(downloadStall)
				progress(n)
			}}
			var n int64
			n, err = io.Copy(w, io.LimitReader(resp.Body, a.Size-offset+1))
			resp.Body.Close()
			offset += n
			if err != nil || offset < a.Size {
				err = &transientError{errors.New("发行包下载中断或实际大小不匹配")}
			}
		}
		stalled := attemptCtx.Err() != nil
		watchdog.Stop()
		cancel()
		if ctx.Err() != nil {
			return errors.New("更新下载已取消")
		}
		if offset > a.Size {
			discard = true
			return &integrityError{errors.New("发行包下载中断或实际大小不匹配")}
		}
		var transient *transientError
		if err != nil && !stalled && !errors.As(err, &transient) {
			return err
		}
		if stalled && err != nil {
			err = errors.New("更新下载长时间没有收到数据，已保留已下载的部分，可稍后继续")
		}
		last = err
	}
	if offset != a.Size || hex.EncodeToString(hash.Sum(nil)) != digest {
		discard = true
		return &integrityError{errors.New("发行包 SHA-256 校验失败，请重新下载")}
	}
	if err := f.Sync(); err != nil {
		return errors.New("无法保存更新文件")
	}
	verified, err := f.Stat()
	if err != nil {
		return errors.New("无法读取已校验的更新文件")
	}
	if err := f.Close(); err != nil {
		return errors.New("无法保存更新文件")
	}
	named, err := os.Lstat(partial)
	if err != nil || !os.SameFile(verified, named) || named.Size() != a.Size {
		return &integrityError{errors.New("已校验的更新文件被替换")}
	}
	if err := os.Rename(partial, path); err != nil {
		return errors.New("无法保存更新文件")
	}
	progress(offset)
	return nil
}

type progressWriter struct {
	writer io.Writer
	notify func(int64)
	total  int64
	last   time.Time
}

func (w *progressWriter) Write(p []byte) (int, error) {
	n, err := w.writer.Write(p)
	w.total += int64(n)
	if n > 0 && time.Since(w.last) >= 250*time.Millisecond {
		w.last = time.Now()
		w.notify(w.total)
	}
	return n, err
}
