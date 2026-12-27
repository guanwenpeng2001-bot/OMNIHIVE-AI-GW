package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const hotReloadCatalogJSON = `{
	"remote-model": {"litellm_provider": "test", "mode": "chat",
		"input_cost_per_token": 1e-06, "output_cost_per_token": 2e-06}
}`

func hotReloadModelJSON(name string, input, output float64) string {
	return `"` + name + `": {"litellm_provider": "test", "mode": "chat",
		"input_cost_per_token": ` + formatFloat(input) + `, "output_cost_per_token": ` + formatFloat(output) + `}`
}

func formatFloat(v float64) string {
	return strconv.FormatFloat(v, 'g', -1, 64)
}

// newHotReloadPricingService 在数据目录里放好目录缓存与 fallback/override 文件并完成首次加载。
// 传空串表示不配置对应文件。
func newHotReloadPricingService(t *testing.T, fallbackJSON, overrideJSON string) *PricingService {
	t.Helper()
	dir := t.TempDir()
	svc := &PricingService{cfg: &config.Config{}}
	svc.cfg.Pricing.DataDir = dir
	require.NoError(t, os.WriteFile(svc.getPricingFilePath(), []byte(hotReloadCatalogJSON), 0644))
	if fallbackJSON != "" {
		svc.cfg.Pricing.FallbackFile = filepath.Join(dir, "fallback.json")
		require.NoError(t, os.WriteFile(svc.cfg.Pricing.FallbackFile, []byte(fallbackJSON), 0644))
	}
	if overrideJSON != "" {
		svc.cfg.Pricing.OverrideFile = filepath.Join(dir, "overrides.json")
		require.NoError(t, os.WriteFile(svc.cfg.Pricing.OverrideFile, []byte(overrideJSON), 0644))
	}
	require.NoError(t, svc.loadPricingData(svc.getPricingFilePath()))
	return svc
}

func TestPricingCustomFilesFingerprint(t *testing.T) {
	svc := &PricingService{cfg: &config.Config{}}
	require.Empty(t, svc.customPricingFilesFingerprint(), "未配置文件返回空串")

	dir := t.TempDir()
	svc.cfg.Pricing.FallbackFile = filepath.Join(dir, "fallback.json")
	missing := svc.customPricingFilesFingerprint()
	require.NotEmpty(t, missing)
	require.Equal(t, missing, svc.customPricingFilesFingerprint(), "同一状态下指纹稳定")

	require.NoError(t, os.WriteFile(svc.cfg.Pricing.FallbackFile, []byte(`{}`), 0644))
	present := svc.customPricingFilesFingerprint()
	require.NotEqual(t, missing, present, "文件出现即视为变化")

	svc.cfg.Pricing.OverrideFile = filepath.Join(dir, "overrides.json")
	require.NoError(t, os.WriteFile(svc.cfg.Pricing.OverrideFile, []byte(`{}`), 0644))
	require.NotEqual(t, present, svc.customPricingFilesFingerprint(), "override 内容参与指纹")
}

func TestPricingHotReload_FallbackChangeRebuildsWithoutTouchingSyncAnchor(t *testing.T) {
	svc := newHotReloadPricingService(t, `{`+hotReloadModelJSON("custom-a", 4e-6, 8e-6)+`}`, "")
	require.InDelta(t, 4e-6, svc.pricingData["custom-a"].InputCostPerToken, 1e-12)
	require.Nil(t, svc.pricingData["custom-b"])
	require.NotEmpty(t, svc.customFilesHash)
	anchor, updated := svc.localHash, svc.lastUpdated

	require.NoError(t, os.WriteFile(svc.cfg.Pricing.FallbackFile, []byte(`{`+
		hotReloadModelJSON("custom-a", 5e-6, 8e-6)+`,`+
		hotReloadModelJSON("custom-b", 1e-6, 3e-6)+`}`), 0644))
	svc.reloadIfCustomFilesChanged()

	require.InDelta(t, 5e-6, svc.pricingData["custom-a"].InputCostPerToken, 1e-12, "改价即时生效")
	require.NotNil(t, svc.pricingData["custom-b"], "新模型即时并入")
	require.InDelta(t, 1e-6, svc.pricingData["remote-model"].InputCostPerToken, 1e-12, "目录条目不受影响")
	require.Equal(t, anchor, svc.localHash, "热重载不得改动远程同步锚点")
	require.Equal(t, updated, svc.lastUpdated)
	require.Equal(t, svc.customPricingFilesFingerprint(), svc.customFilesHash)
}

func TestPricingHotReload_UnchangedFilesSkipRebuild(t *testing.T) {
	svc := newHotReloadPricingService(t,
		`{`+hotReloadModelJSON("custom-a", 4e-6, 8e-6)+`}`,
		`{"remote-model": {"input_cost_per_token": 7e-06}}`)
	svc.pricingData["sentinel"] = &LiteLLMModelPricing{}

	svc.reloadIfCustomFilesChanged()

	require.Contains(t, svc.pricingData, "sentinel", "指纹未变时不得重建")
}

func TestPricingHotReload_OverrideChangePatchesCatalogAndAddsModels(t *testing.T) {
	svc := newHotReloadPricingService(t, "", `{"remote-model": {"input_cost_per_token": 7e-06}}`)
	require.InDelta(t, 7e-6, svc.pricingData["remote-model"].InputCostPerToken, 1e-12)

	require.NoError(t, os.WriteFile(svc.cfg.Pricing.OverrideFile, []byte(`{
		"remote-model": {"input_cost_per_token": 9e-06},
		`+hotReloadModelJSON("override-new-model", 5e-6, 1e-5)+`}`), 0644))
	svc.reloadIfCustomFilesChanged()

	require.InDelta(t, 9e-6, svc.pricingData["remote-model"].InputCostPerToken, 1e-12)
	require.InDelta(t, 2e-6, svc.pricingData["remote-model"].OutputCostPerToken, 1e-12, "未覆盖字段保持目录值")
	require.NotNil(t, svc.pricingData["override-new-model"])

	// 清空补丁：目录条目回到原价，补丁新增的模型随之消失。
	require.NoError(t, os.WriteFile(svc.cfg.Pricing.OverrideFile, []byte(`{}`), 0644))
	svc.reloadIfCustomFilesChanged()

	require.InDelta(t, 1e-6, svc.pricingData["remote-model"].InputCostPerToken, 1e-12)
	require.Nil(t, svc.pricingData["override-new-model"])
}

func TestPricingHotReload_InvalidFileKeepsCurrentDataUntilFixed(t *testing.T) {
	svc := newHotReloadPricingService(t, `{`+hotReloadModelJSON("custom-a", 4e-6, 8e-6)+`}`, "")
	before := svc.customFilesHash

	require.NoError(t, os.WriteFile(svc.cfg.Pricing.FallbackFile, []byte(`{"custom-a": {"input_cost_per_token": `), 0644))
	svc.reloadIfCustomFilesChanged()
	require.InDelta(t, 4e-6, svc.pricingData["custom-a"].InputCostPerToken, 1e-12, "半写文件不得替换数据")
	require.Equal(t, before, svc.customFilesHash, "指纹不更新，下一轮继续尝试")

	require.NoError(t, os.WriteFile(svc.cfg.Pricing.FallbackFile, []byte(`{`+hotReloadModelJSON("custom-a", 6e-6, 8e-6)+`}`), 0644))
	svc.reloadIfCustomFilesChanged()
	require.InDelta(t, 6e-6, svc.pricingData["custom-a"].InputCostPerToken, 1e-12, "文件修好后正常重建")
	require.NotEqual(t, before, svc.customFilesHash)
}

// 删除文件等于清空该层：override 补丁撤销、fallback 独有模型消失，都在下一轮比对时生效，
// 且缺失状态被记录，之后不会每轮重建。
func TestPricingHotReload_DeletedFileDropsItsLayer(t *testing.T) {
	svc := newHotReloadPricingService(t,
		`{`+hotReloadModelJSON("custom-a", 4e-6, 8e-6)+`}`,
		`{"remote-model": {"input_cost_per_token": 7e-06}}`)
	require.NotNil(t, svc.pricingData["custom-a"])
	require.InDelta(t, 7e-6, svc.pricingData["remote-model"].InputCostPerToken, 1e-12)

	require.NoError(t, os.Remove(svc.cfg.Pricing.OverrideFile))
	svc.reloadIfCustomFilesChanged()
	require.InDelta(t, 1e-6, svc.pricingData["remote-model"].InputCostPerToken, 1e-12, "删除 override 后目录条目回到原价")
	require.NotNil(t, svc.pricingData["custom-a"], "fallback 层不受影响")

	require.NoError(t, os.Remove(svc.cfg.Pricing.FallbackFile))
	svc.reloadIfCustomFilesChanged()
	require.Nil(t, svc.pricingData["custom-a"], "删除 fallback 后其独有模型消失")
	require.InDelta(t, 1e-6, svc.pricingData["remote-model"].InputCostPerToken, 1e-12, "目录条目不受影响")

	svc.pricingData["sentinel"] = &LiteLLMModelPricing{}
	svc.reloadIfCustomFilesChanged()
	require.Contains(t, svc.pricingData, "sentinel", "缺失状态已记录，不得每轮重建")

	require.NoError(t, os.WriteFile(svc.cfg.Pricing.FallbackFile, []byte(`{`+hotReloadModelJSON("custom-a", 4e-6, 8e-6)+`}`), 0644))
	svc.reloadIfCustomFilesChanged()
	require.NotNil(t, svc.pricingData["custom-a"], "文件重新出现即恢复")
}

type stubPricingRemoteClient struct{ body string }

func (c stubPricingRemoteClient) FetchPricingJSON(context.Context, string) ([]byte, error) {
	return []byte(c.body), nil
}

func (c stubPricingRemoteClient) FetchHashText(context.Context, string) (string, error) {
	return "", nil
}

type startupPricingRemoteClient struct {
	pricingCalls int
	hashCalls    int
	hashValue    string
	hashErr      error
}

func (c *startupPricingRemoteClient) FetchPricingJSON(context.Context, string) ([]byte, error) {
	c.pricingCalls++
	return nil, errors.New("unexpected pricing download")
}

func (c *startupPricingRemoteClient) FetchHashText(context.Context, string) (string, error) {
	c.hashCalls++
	return c.hashValue, c.hashErr
}

func TestPricingStartupSidecar(t *testing.T) {
	hash := sha256.Sum256([]byte(hotReloadCatalogJSON))
	currentHash := hex.EncodeToString(hash[:])
	oldHash := strings.Repeat("0", sha256.Size*2) + "\n"

	for _, tc := range []struct {
		name        string
		sidecar     string
		wantSidecar string
		kind        string
		remoteHash  bool
		remoteError bool
		failRename  bool
		wantRename  bool
		readOnly    bool
	}{
		{name: "repairs stale sidecar", sidecar: oldHash, wantSidecar: currentHash + "\n", wantRename: true, readOnly: true},
		{name: "current sidecar is unchanged", sidecar: currentHash + "\n", wantSidecar: currentHash + "\n"},
		{name: "equivalent sidecar is unchanged", sidecar: strings.ToUpper(currentHash) + "\r\n", wantSidecar: strings.ToUpper(currentHash) + "\r\n"},
		{name: "missing sidecar stays missing", kind: "missing"},
		{name: "directory sidecar is ignored", kind: "directory"},
		{name: "symlink sidecar is ignored", kind: "symlink", sidecar: oldHash, wantSidecar: oldHash},
		{name: "oversized sidecar is repaired", sidecar: strings.Repeat("x", 1<<20), wantSidecar: currentHash + "\n", wantRename: true},
		{name: "repair failure is advisory", sidecar: oldHash, wantSidecar: oldHash, failRename: true, wantRename: true},
		{name: "remote anchor is preserved", sidecar: oldHash, wantSidecar: oldHash, remoteHash: true},
		{name: "remote anchor is preserved when hash fetch fails", sidecar: oldHash, wantSidecar: oldHash, remoteHash: true, remoteError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			cfg := &config.Config{}
			cfg.Pricing.DataDir = dir
			cfg.Pricing.UpdateIntervalHours = 24
			if tc.remoteHash {
				cfg.Pricing.HashURL = "https://example.com/pricing.sha256"
			}
			client := &startupPricingRemoteClient{hashValue: currentHash}
			if tc.remoteError {
				client.hashErr = errors.New("remote hash unavailable")
			}
			svc := NewPricingService(cfg, client)
			pricingFile, hashFile := svc.getPricingFilePath(), svc.getHashFilePath()
			require.NoError(t, os.WriteFile(pricingFile, []byte(hotReloadCatalogJSON), 0644))
			catalogTime := time.Now().Add(-time.Hour).Round(time.Second)
			require.NoError(t, os.Chtimes(pricingFile, catalogTime, catalogTime))
			pricingBefore, err := os.Stat(pricingFile)
			require.NoError(t, err)

			switch tc.kind {
			case "missing":
			case "directory":
				require.NoError(t, os.Mkdir(hashFile, 0755))
			case "symlink":
				target := filepath.Join(dir, "other.sha256")
				require.NoError(t, os.WriteFile(target, []byte(tc.sidecar), 0644))
				if err := os.Symlink(target, hashFile); err != nil {
					t.Skipf("symlinks are unavailable: %v", err)
				}
			default:
				require.NoError(t, os.WriteFile(hashFile, []byte(tc.sidecar), 0644))
				oldTime := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
				require.NoError(t, os.Chtimes(hashFile, oldTime, oldTime))
				if tc.readOnly && runtime.GOOS != "windows" {
					require.NoError(t, os.Chmod(hashFile, 0444))
				}
			}
			var sidecarBefore os.FileInfo
			if tc.kind != "missing" {
				sidecarBefore, err = os.Lstat(hashFile)
				require.NoError(t, err)
			}

			originalRename := renamePricingFile
			t.Cleanup(func() { renamePricingFile = originalRename })
			var renameCount int
			var beforeReplace []byte
			renamePricingFile = func(oldpath, newpath string) error {
				if newpath == hashFile {
					renameCount++
					if tc.name == "repairs stale sidecar" {
						beforeReplace, err = os.ReadFile(hashFile)
						require.NoError(t, err)
					}
					if tc.failRename {
						return errors.New("sidecar rename blocked")
					}
				}
				return originalRename(oldpath, newpath)
			}

			logSink, restore := captureStructuredLog(t)
			defer restore()
			require.NoError(t, svc.Initialize())
			defer svc.Stop()

			assert.Zero(t, client.pricingCalls)
			if tc.remoteHash {
				assert.Equal(t, 1, client.hashCalls)
			} else {
				assert.Zero(t, client.hashCalls)
			}
			price := svc.GetModelPricing("remote-model")
			require.NotNil(t, price)
			assert.InDelta(t, 1e-6, price.InputCostPerToken, 1e-12)
			assert.Equal(t, currentHash[:8], svc.GetStatus()["local_hash"])
			pricingAfter, err := os.Stat(pricingFile)
			require.NoError(t, err)
			assert.True(t, pricingBefore.ModTime().Equal(pricingAfter.ModTime()))
			catalog, err := os.ReadFile(pricingFile)
			require.NoError(t, err)
			assert.Equal(t, hotReloadCatalogJSON, string(catalog))

			assert.Equal(t, tc.wantRename, renameCount > 0, "sidecar replacement")
			if tc.name == "repairs stale sidecar" {
				assert.Equal(t, tc.sidecar, string(beforeReplace), "old hash must remain until atomic replacement")
			}
			if tc.failRename {
				assert.True(t, logSink.ContainsMessageAtLevel("save pricing hash", "warn"))
			}
			sidecarAfter, statErr := os.Lstat(hashFile)
			if tc.kind == "missing" {
				assert.True(t, os.IsNotExist(statErr))
				return
			}
			require.NoError(t, statErr)
			if !tc.wantRename || tc.failRename {
				assert.True(t, os.SameFile(sidecarBefore, sidecarAfter), "unchanged sidecar must not be replaced")
				assert.True(t, sidecarBefore.ModTime().Equal(sidecarAfter.ModTime()))
			}
			if tc.kind == "directory" {
				assert.True(t, sidecarAfter.IsDir())
				return
			}
			if tc.kind == "symlink" {
				assert.NotZero(t, sidecarAfter.Mode()&os.ModeSymlink)
			}
			sidecar, err := os.ReadFile(hashFile)
			require.NoError(t, err)
			if !assert.LessOrEqual(t, len(sidecar), sha256.Size*2+2, "sidecar must have a short digest") {
				return
			}
			assert.Equal(t, tc.wantSidecar, string(sidecar))
		})
	}
}

func TestPricingRemoteSyncSidecar(t *testing.T) {
	const newCatalog = `{"remote-model":{"litellm_provider":"test","mode":"chat","input_cost_per_token":0.000007,"output_cost_per_token":0.000002}}`
	hash := sha256.Sum256([]byte(newCatalog))
	newHash := hex.EncodeToString(hash[:])
	for _, tc := range []struct {
		name       string
		sidecarDir bool
		failJSON   bool
	}{
		{name: "replaces existing sidecar"},
		{name: "sidecar failure is advisory", sidecarDir: true},
		{name: "JSON failure preserves old state", failJSON: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := newHotReloadPricingService(t, "", "")
			svc.cfg.Pricing.RemoteURL = "https://example.com/pricing.json"
			svc.remoteClient = stubPricingRemoteClient{body: newCatalog}
			pricingFile, hashFile := svc.getPricingFilePath(), svc.getHashFilePath()
			const oldSidecar = "previous hash\n"
			if tc.sidecarDir {
				require.NoError(t, os.Mkdir(hashFile, 0755))
			} else {
				require.NoError(t, os.WriteFile(hashFile, []byte(oldSidecar), 0644))
			}
			oldTime := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
			require.NoError(t, os.Chtimes(pricingFile, oldTime, oldTime))
			require.NoError(t, svc.loadPricingData(pricingFile))
			oldStatus := svc.GetStatus()

			originalRename := renamePricingFile
			t.Cleanup(func() { renamePricingFile = originalRename })
			jsonError := errors.New("JSON rename blocked")
			var sidecarRename bool
			var sidecarBeforeRename []byte
			renamePricingFile = func(oldpath, newpath string) error {
				if newpath == pricingFile && tc.failJSON {
					return jsonError
				}
				if newpath == hashFile {
					sidecarRename = true
					if !tc.sidecarDir {
						var err error
						sidecarBeforeRename, err = os.ReadFile(hashFile)
						require.NoError(t, err)
					}
				}
				return originalRename(oldpath, newpath)
			}

			logSink, restore := captureStructuredLog(t)
			defer restore()
			err := svc.syncWithRemote()
			diskJSON, readErr := os.ReadFile(pricingFile)
			require.NoError(t, readErr)
			price := svc.GetModelPricing("remote-model")
			require.NotNil(t, price)
			if tc.failJSON {
				require.ErrorIs(t, err, jsonError)
				assert.Equal(t, hotReloadCatalogJSON, string(diskJSON))
				assert.InDelta(t, 1e-6, price.InputCostPerToken, 1e-12)
				assert.Equal(t, oldStatus, svc.GetStatus())
				sidecar, readErr := os.ReadFile(hashFile)
				require.NoError(t, readErr)
				assert.Equal(t, oldSidecar, string(sidecar))
				assert.False(t, sidecarRename)
				return
			}

			assert.NoError(t, err)
			assert.Equal(t, newCatalog, string(diskJSON))
			assert.InDelta(t, 7e-6, price.InputCostPerToken, 1e-12)
			status := svc.GetStatus()
			assert.Equal(t, 1, status["model_count"])
			assert.Equal(t, newHash[:8], status["local_hash"])
			updated, ok := status["last_updated"].(time.Time)
			require.True(t, ok)
			assert.True(t, updated.After(oldTime))
			if tc.sidecarDir {
				info, statErr := os.Stat(hashFile)
				require.NoError(t, statErr)
				assert.True(t, info.IsDir())
				assert.True(t, logSink.ContainsMessageAtLevel("save pricing hash", "warn"))
			} else {
				sidecar, readErr := os.ReadFile(hashFile)
				require.NoError(t, readErr)
				assert.Equal(t, newHash+"\n", string(sidecar))
				assert.True(t, sidecarRename, "existing sidecar must be replaced atomically")
				assert.Equal(t, oldSidecar, string(sidecarBeforeRename))
				assert.False(t, logSink.ContainsMessageAtLevel("save pricing hash", "warn"))
			}
		})
	}
}

// 远程下载重建后指纹必须同步到当前文件内容，否则下一轮定时比对会多做一次无意义重载。
func TestPricingHotReload_DownloadRefreshesFingerprint(t *testing.T) {
	svc := newHotReloadPricingService(t, `{`+hotReloadModelJSON("custom-a", 4e-6, 8e-6)+`}`, "")
	svc.cfg.Pricing.RemoteURL = "https://example.com/pricing.json"
	svc.remoteClient = stubPricingRemoteClient{body: hotReloadCatalogJSON}
	require.NoError(t, os.WriteFile(svc.cfg.Pricing.FallbackFile, []byte(`{`+hotReloadModelJSON("custom-b", 1e-6, 3e-6)+`}`), 0644))

	require.NoError(t, svc.downloadPricingData())

	require.NotNil(t, svc.pricingData["custom-b"])
	require.Nil(t, svc.pricingData["custom-a"])
	require.Equal(t, svc.customPricingFilesFingerprint(), svc.customFilesHash)

	svc.pricingData["sentinel"] = &LiteLLMModelPricing{}
	svc.reloadIfCustomFilesChanged()
	require.Contains(t, svc.pricingData, "sentinel", "下载已消化文件变化，不得再次重建")
}

// 只配置了 fallback/override 而没有 remote_url 时调度器也要运行，否则文件改动无人比对。
func TestPricingSchedulerStartsForCustomFilesWithoutRemoteURL(t *testing.T) {
	svc := NewPricingService(&config.Config{Pricing: config.PricingConfig{
		RemoteURL:    "",
		FallbackFile: filepath.Join(t.TempDir(), "fallback.json"),
	}}, nil)

	svc.startUpdateScheduler()
	done := make(chan struct{})
	go func() {
		svc.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		t.Fatal("custom file watch must keep the scheduler running")
	case <-time.After(50 * time.Millisecond):
	}

	svc.Stop()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("scheduler must exit after Stop")
	}
}
