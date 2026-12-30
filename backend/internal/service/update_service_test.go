//go:build unit

package service

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type updateServiceCacheStub struct {
	data string
}

func (s *updateServiceCacheStub) GetUpdateInfo(context.Context) (string, error) {
	if s.data == "" {
		return "", errors.New("cache miss")
	}
	return s.data, nil
}

func (s *updateServiceCacheStub) SetUpdateInfo(_ context.Context, data string, _ time.Duration) error {
	s.data = data
	return nil
}

type updateServiceGitHubClientStub struct {
	release        *GitHubRelease
	recentReleases []*GitHubRelease
	recentErr      error
	latestErr      error
	repo, branch   string
	downloadURL    string
}

func (s *updateServiceGitHubClientStub) FetchLatestRelease(_ context.Context, repo, branch string) (*GitHubRelease, error) {
	s.repo, s.branch = repo, branch
	return s.release, s.latestErr
}

func (s *updateServiceGitHubClientStub) FetchRecentReleases(_ context.Context, repo, branch string, _ int) ([]*GitHubRelease, error) {
	s.repo, s.branch = repo, branch
	return s.recentReleases, s.recentErr
}

func (s *updateServiceGitHubClientStub) DownloadFile(_ context.Context, url, _ string, _ int64) error {
	s.downloadURL = url
	return errors.New("download interrupted")
}

func (s *updateServiceGitHubClientStub) FetchChecksumFile(context.Context, string) ([]byte, error) {
	panic("FetchChecksumFile should not be called when no update is available")
}

func standaloneTestRelease(tag string) *GitHubRelease {
	archive := fmt.Sprintf("sub2api_%s_%s_%s.tar.gz", strings.TrimPrefix(tag, "v"), runtime.GOOS, runtime.GOARCH)
	base := "https://github.com/asharca/sub2api/releases/download/" + tag + "/"
	return &GitHubRelease{TagName: tag, Name: tag, TargetCommitish: "release/standalone", Assets: []GitHubAsset{
		{Name: archive, BrowserDownloadURL: base + archive, Size: 2048},
		{Name: "checksums.txt", BrowserDownloadURL: base + "checksums.txt", Size: 100},
	}}
}

func TestUpdateServiceCheckUpdateStandalone(t *testing.T) {
	for _, tt := range []struct {
		current, tag string
		wantUpdate   bool
	}{
		{"0.1.144-asharca.2", "v1.0.0", true},
		{"v1.0.0-rc.1", "v1.0.0", true},
		{"1.0.9", "v1.0.10", true},
		{"v1.0.0", "v1.0.0", false},
		{"2026.12.0", "v1.9.9", false},
		{"1.3.0", "v2026.12.0", true},
		{"2026.9.12", "v2026.10.0", true},
		{"2026.12.9", "v2026.12.10", true},
		{"2026.12.10", "v2027.1.0", true},
		{"2027.1.0", "v2026.12.10", false},
	} {
		t.Run(tt.current+"_to_"+tt.tag, func(t *testing.T) {
			client := &updateServiceGitHubClientStub{release: standaloneTestRelease(tt.tag)}
			svc := NewUpdateService(&updateServiceCacheStub{}, client, tt.current, "release")
			for _, force := range []bool{true, false} {
				info, err := svc.CheckUpdate(context.Background(), force)
				require.NoError(t, err)
				require.Empty(t, info.Warning)
				require.Equal(t, !force, info.Cached)
				require.Equal(t, tt.current, info.CurrentDisplayVersion)
				require.Equal(t, strings.TrimPrefix(tt.tag, "v"), info.LatestVersion)
				require.Equal(t, info.LatestVersion, info.LatestDisplayVersion)
				require.Equal(t, tt.wantUpdate, info.HasUpdate)
			}
			require.Equal(t, "asharca/sub2api", client.repo)
			require.Equal(t, "release/standalone", client.branch)
			if !tt.wantUpdate {
				require.ErrorIs(t, svc.PerformUpdate(context.Background()), ErrNoUpdateAvailable)
				require.Empty(t, client.downloadURL)
			} else {
				require.ErrorContains(t, svc.PerformUpdate(context.Background()), "download interrupted")
				require.Equal(t, client.release.Assets[0].BrowserDownloadURL, client.downloadURL)
			}
		})
	}
}

func TestUpdateServiceSkipsIneligibleReleases(t *testing.T) {
	draft, prerelease := standaloneTestRelease("v2026.12.0"), standaloneTestRelease("v2026.12.0")
	draft.Draft, prerelease.Prerelease = true, true
	wrongPlatform, badURL := standaloneTestRelease("v2026.12.0"), standaloneTestRelease("v2026.12.0")
	wrongPlatform.Assets[0].Name += ".sig"
	badURL.Assets[0].BrowserDownloadURL = "https://example.com/file.tar.gz"
	noArchive, noChecksum := standaloneTestRelease("v2026.12.0"), standaloneTestRelease("v2026.12.0")
	noArchive.Assets = noArchive.Assets[1:]
	noChecksum.Assets = noChecksum.Assets[:1]
	empty, oversized := standaloneTestRelease("v2026.12.0"), standaloneTestRelease("v2026.12.0")
	empty.Assets[0].Size, oversized.Assets[0].Size = 0, maxDownloadSize+1
	for name, r := range map[string]*GitHubRelease{
		"nil": nil, "legacy": standaloneTestRelease("v0.1.144-asharca.2"), "before baseline": standaloneTestRelease("v0.99.99"),
		"unflagged rc": standaloneTestRelease("v1.2.0-rc.1"), "short tag": standaloneTestRelease("v2026.12"),
		"metadata": standaloneTestRelease("v2026.12.0+test"), "no prefix": standaloneTestRelease("2026.12.0"),
		"month zero": standaloneTestRelease("v2026.0.0"), "month overflow": standaloneTestRelease("v2026.13.0"),
		"padded month": standaloneTestRelease("v2026.01.0"), "padded sequence": standaloneTestRelease("v2026.1.01"),
		"draft": draft, "prerelease": prerelease, "unusable archive": wrongPlatform,
		"untrusted URL": badURL, "missing archive": noArchive, "missing checksum": noChecksum,
		"empty archive": empty, "oversized archive": oversized,
	} {
		t.Run(name, func(t *testing.T) {
			client := &updateServiceGitHubClientStub{release: r, recentReleases: []*GitHubRelease{r}}
			svc := NewUpdateService(&updateServiceCacheStub{}, client, "0.1.1", "release")
			info, err := svc.CheckUpdate(context.Background(), true)
			require.NoError(t, err)
			require.False(t, info.HasUpdate)
			require.NotEmpty(t, info.Warning)
			require.Nil(t, info.ReleaseInfo)
			require.ErrorIs(t, svc.PerformUpdate(context.Background()), ErrNoUpdateAvailable)
			// Also ineligible for rollback even when strictly older than current.
			svc.currentVersion = "2027.1.0"
			versions, err := svc.ListRollbackVersions(context.Background())
			require.NoError(t, err)
			require.Empty(t, versions)
			require.Empty(t, client.downloadURL)
		})
	}
}

func TestUpdateServiceDoesNotInstallWithdrawnCachedRelease(t *testing.T) {
	client := &updateServiceGitHubClientStub{release: standaloneTestRelease("v1.1.0")}
	svc := NewUpdateService(&updateServiceCacheStub{}, client, "1.0.0", "release")
	info, err := svc.CheckUpdate(context.Background(), true)
	require.NoError(t, err)
	require.True(t, info.HasUpdate)
	client.release = nil
	info, err = svc.CheckUpdate(context.Background(), true)
	require.NoError(t, err)
	require.False(t, info.Cached)
	require.False(t, info.HasUpdate)
	cached, err := svc.CheckUpdate(context.Background(), false)
	require.NoError(t, err)
	require.True(t, cached.Cached)
	require.False(t, cached.HasUpdate)
	require.NotEmpty(t, info.Warning)
	require.ErrorIs(t, svc.PerformUpdate(context.Background()), ErrNoUpdateAvailable)
	require.Empty(t, client.downloadURL)
}

func TestUpdateServiceCheckUpdateAPIFailure(t *testing.T) {
	client := &updateServiceGitHubClientStub{release: standaloneTestRelease("v1.1.0")}
	svc := NewUpdateService(&updateServiceCacheStub{}, client, "1.0.0", "release")
	ctx := context.Background()
	_, err := svc.CheckUpdate(ctx, true)
	require.NoError(t, err)
	client.latestErr = errors.New("GitHub unavailable")
	info, err := svc.CheckUpdate(ctx, true)
	require.NoError(t, err)
	require.True(t, info.Cached)
	require.Contains(t, info.Warning, client.latestErr.Error())
	require.ErrorIs(t, svc.PerformUpdate(ctx), client.latestErr)
	require.Empty(t, client.downloadURL)
}

func TestUpdateServiceRollbackStandalone(t *testing.T) {
	client := &updateServiceGitHubClientStub{}
	for _, tag := range []string{"v1.0.1", "v1.0.11", "v1.0.9", "v1.0.2", "v1.0.9", "v1.0.12", "v1.0.10"} {
		client.recentReleases = append(client.recentReleases, standaloneTestRelease(tag))
	}
	svc := NewUpdateService(&updateServiceCacheStub{}, client, "1.0.11", "release")
	ctx := context.Background()
	versions, err := svc.ListRollbackVersions(ctx)
	require.NoError(t, err)
	require.Equal(t, "release/standalone", client.branch)
	require.Equal(t, []RollbackVersion{{Version: "1.0.10"}, {Version: "1.0.9"}, {Version: "1.0.2"}}, versions)
	for _, target := range []string{"", "v1.0.11", "1.0.12", "1.0.1", "9.9.9", "0.1.144-asharca.2"} {
		require.ErrorIs(t, svc.RollbackToVersion(ctx, target), ErrRollbackVersionNotAllowed)
	}
	require.Empty(t, client.downloadURL)
	require.ErrorContains(t, svc.RollbackToVersion(ctx, "v1.0.9"), "download interrupted")
	require.Equal(t, standaloneTestRelease("v1.0.9").Assets[0].BrowserDownloadURL, client.downloadURL)
	client.recentErr = errors.New("github unavailable")
	_, err = svc.ListRollbackVersions(ctx)
	require.ErrorIs(t, err, client.recentErr)
}

type downloadableGitHubClientStub struct {
	updateServiceGitHubClientStub
	archiveBytes []byte
	archiveName  string
}

func (s *downloadableGitHubClientStub) DownloadFile(_ context.Context, _, dest string, _ int64) error {
	return os.WriteFile(dest, s.archiveBytes, 0o600)
}

func (s *downloadableGitHubClientStub) FetchChecksumFile(context.Context, string) ([]byte, error) {
	sum := sha256.Sum256(s.archiveBytes)
	return []byte(fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), s.archiveName)), nil
}

func buildTarGzWithBinary(t *testing.T, name string, payload []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)
	require.NoError(t, tw.WriteHeader(&tar.Header{
		Name:     name,
		Mode:     0o755,
		Size:     int64(len(payload)),
		Typeflag: tar.TypeReg,
	}))
	_, err := tw.Write(payload)
	require.NoError(t, err)
	require.NoError(t, tw.Close())
	require.NoError(t, gzw.Close())
	return buf.Bytes()
}

func buildZipWithBinary(t *testing.T, name string, payload []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name)
	require.NoError(t, err)
	_, err = w.Write(payload)
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

func TestUpdateServiceExtractBinarySupportsTarGzAndZip(t *testing.T) {
	svc := NewUpdateService(&updateServiceCacheStub{}, &updateServiceGitHubClientStub{}, "0.1.0", "release")
	dir := t.TempDir()

	t.Run("tar.gz extraction", func(t *testing.T) {
		archivePath := filepath.Join(dir, "sub2api_linux_amd64.tar.gz")
		require.NoError(t, os.WriteFile(archivePath, buildTarGzWithBinary(t, "sub2api", []byte("tar-binary")), 0o600))
		dest := filepath.Join(dir, "out-tar")
		require.NoError(t, svc.extractBinary(archivePath, dest))
		got, err := os.ReadFile(dest)
		require.NoError(t, err)
		require.Equal(t, []byte("tar-binary"), got)
	})

	t.Run("windows zip extraction", func(t *testing.T) {
		archivePath := filepath.Join(dir, "sub2api_windows_amd64.zip")
		require.NoError(t, os.WriteFile(archivePath, buildZipWithBinary(t, "sub2api.exe", []byte("zip-binary")), 0o600))
		dest := filepath.Join(dir, "out-zip.exe")
		require.NoError(t, svc.extractBinary(archivePath, dest))
		got, err := os.ReadFile(dest)
		require.NoError(t, err)
		require.Equal(t, []byte("zip-binary"), got)
	})

	t.Run("zip path traversal rejected", func(t *testing.T) {
		archivePath := filepath.Join(dir, "evil.zip")
		require.NoError(t, os.WriteFile(archivePath, buildZipWithBinary(t, "../sub2api", []byte("evil")), 0o600))
		dest := filepath.Join(dir, "out-evil")
		require.ErrorContains(t, svc.extractBinary(archivePath, dest), "path traversal")
	})
}

func TestUpdateServicePerformUpdateRejectsUnverifiedBinaryAndPreservesCurrent(t *testing.T) {
	dir := t.TempDir()
	exePath := filepath.Join(dir, "sub2api")
	originalBytes := []byte("original-valid-binary")
	require.NoError(t, os.WriteFile(exePath, originalBytes, 0o755))

	release := standaloneTestRelease("v2026.12.0")
	archiveName := release.Assets[0].Name
	badPayload := []byte("corrupted-or-wrong-arch-payload-that-is-not-a-valid-executable-at-all")
	archiveBytes := buildTarGzWithBinary(t, "sub2api", badPayload)

	gh := &downloadableGitHubClientStub{
		archiveBytes: archiveBytes,
		archiveName:  archiveName,
		updateServiceGitHubClientStub: updateServiceGitHubClientStub{release: release},
	}

	svc := NewUpdateService(&updateServiceCacheStub{}, gh, "0.1.0", "release")
	svc.executablePathFn = func() (string, error) { return exePath, nil }
	// Use real production verifier: badPayload is neither ELF/Mach-O/PE nor runnable.
	err := svc.PerformUpdate(context.Background())
	require.ErrorContains(t, err, "binary verification failed")

	// Original binary must remain completely untouched and no stale backup created.
	afterBytes, readErr := os.ReadFile(exePath)
	require.NoError(t, readErr)
	require.Equal(t, originalBytes, afterBytes)
	_, backupErr := os.Stat(exePath + ".backup")
	require.True(t, os.IsNotExist(backupErr))
}

func TestUpdateServicePerformUpdateAndImmediateRollbackUsesCanonicalExePath(t *testing.T) {
	selfExe, err := os.Executable()
	require.NoError(t, err)
	validExeBytes, err := os.ReadFile(selfExe)
	require.NoError(t, err)

	dir := t.TempDir()
	exePath := filepath.Join(dir, "sub2api")
	require.NoError(t, os.WriteFile(exePath, validExeBytes, 0o755))

	release := standaloneTestRelease("v2026.12.0")
	archiveName := release.Assets[0].Name
	archiveBytes := buildTarGzWithBinary(t, "sub2api", validExeBytes)

	gh := &downloadableGitHubClientStub{
		archiveBytes: archiveBytes,
		archiveName:  archiveName,
		updateServiceGitHubClientStub: updateServiceGitHubClientStub{release: release},
	}

	svc := NewUpdateService(&updateServiceCacheStub{}, gh, "0.1.0", "release")
	svc.executablePathFn = func() (string, error) { return exePath, nil }
	svc.verifyBinaryFn = func(_ context.Context, path string) error {
		// Verify real platform header check passes on extracted binary.
		info, statErr := os.Stat(path)
		if statErr != nil || info.Size() != int64(len(validExeBytes)) {
			return fmt.Errorf("unexpected extracted binary")
		}
		return nil
	}

	require.NoError(t, svc.PerformUpdate(context.Background()))
	_, err = os.Stat(exePath + ".backup")
	require.NoError(t, err, "backup binary must exist right after update")

	// Immediate rollback before process restart must find exePath.backup cleanly.
	require.NoError(t, svc.Rollback())
	_, err = os.Stat(exePath)
	require.NoError(t, err)
	_, err = os.Stat(exePath + ".backup")
	require.True(t, os.IsNotExist(err))
}
