package app

import (
	"crypto/rand"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"syscall"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"

	"github.com/nelvko/lazyclash/internal/diagnostic"
)

type manifest struct {
	Backend            string                 `json:"backend"`
	TUN                bool                   `json:"tun"`
	LifecycleSHA       string                 `json:"lifecycle_sha256,omitempty"`
	Build              *buildRecord           `json:"build,omitempty"`
	EditNotices        int                    `json:"edit_notices,omitempty"`
	ID                 string                 `json:"id"`
	Service            string                 `json:"service"`
	Version            string                 `json:"version"`
	Controller         string                 `json:"controller"`
	PausedController   *savedController       `json:"paused_controller,omitempty"` // Settings to restore when the network listeners are enabled again.
	Secret             string                 `json:"secret"`
	Port               int                    `json:"mixed_port"`
	Applied            string                 `json:"applied"`
	Mode               string                 `json:"mode"`
	SecretRevision     string                 `json:"secret_revision,omitempty"`
	Listeners          mihomo.ListenerOptions `json:"listeners"`
	accessRules        mihomo.AccessRules     // Instance policy read from the verified config.
	proxyUsers         []string               // Read from the verified config; never duplicate passwords in the manifest.
	CoreSettings       mihomo.GeneralSettings `json:"core_settings"`
	DNSOverride        mihomo.DNSOverride     `json:"dns_override,omitzero"`
	GeoScheduleAtStart *runningGeoSchedule    `json:"geo_schedule_at_start,omitempty"`
	GeoSources         map[string]string      `json:"geo_sources,omitempty"`
	SHA                string                 `json:"config_sha256"`
	BinarySHA          string                 `json:"binary_sha256"`
}

func (m manifest) selectedProfile() string {
	if m.Applied == "default" {
		return ""
	}
	return m.Applied
}

var generationName = regexp.MustCompile(`^generations/g-[a-f0-9]{24}$`)

const generationRecipeSourceFile = "recipe-source.yaml"

func (p *pinnedProfileRecipe) validSource() bool {
	return p != nil && p.Core == "mihomo" && len(p.Source) > 0 && len(p.Source) <= profile.MaxDocumentSize &&
		digest([]byte(p.Source)) == p.Revision
}

// A built-in generation has no subscription source. Named generations may
// only be rebuilt from the source pinned by that generation's own manifest.
func (m manifest) expectsRecipeSource() (bool, error) {
	if m.Applied != "" && m.Applied != "default" && !profile.ValidID(m.Applied) {
		return false, missingPinnedRecipe()
	}
	if m.Build == nil {
		// Existing emergency controls can still use the verified deployed
		// configuration. A missing recipe never falls back to saved inputs.
		return false, nil
	}
	if m.Applied == "default" || m.Applied == "" {
		if m.Build.Profile == "default" && m.Build.Recipe == nil {
			return false, nil
		}
		return false, missingPinnedRecipe()
	}
	if m.Build.Profile != m.Applied || m.Build.Recipe == nil || m.Build.Recipe.Core != "mihomo" {
		return false, missingPinnedRecipe()
	}
	return true, nil
}

// readGenerationRecipeSource checks the contents without ever replacing the
// manifest pin with the newest source in the subscription directory.
func readGenerationRecipeSource(dir string, m *manifest, rootOwned bool) error {
	required, err := m.expectsRecipeSource()
	if err != nil {
		return err
	}
	path := filepath.Join(dir, generationRecipeSourceFile)
	if !required {
		if m.Build == nil && profile.ValidID(m.Applied) {
			return nil // The missing manifest recipe leaves any old pin unclaimed.
		}
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return missingPinnedRecipe()
	}
	if rootOwned {
		if err := trustedRootFile(path); err != nil {
			return err
		}
	}
	raw, err := store.Read(path)
	if err != nil {
		return missingPinnedRecipe()
	}
	m.Build.Recipe.Source = string(raw)
	if !m.Build.Recipe.validSource() {
		return missingPinnedRecipe()
	}
	return nil
}

func (a *App) paths() (string, string, string) {
	return filepath.Join(a.Home, "installation", "mihomo"), filepath.Join(a.Home, "installation", "current", "config.yaml"), filepath.Join(a.Home, "installation", "runtime")
}
func randomID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
func digest(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
func fileDigest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return hashContents(f)
}

func hashContents(r io.Reader) (string, error) {
	h := sha256.New()
	_, err := io.Copy(h, r)
	return hex.EncodeToString(h.Sum(nil)), err
}

// The managed unit runs this local binary. Mihomo's /version endpoint
// reports a version but no operating system, and a stopped core has no API.
func installedCoreOS(binary string) string {
	info, err := buildinfo.ReadFile(binary)
	if err == nil {
		for _, setting := range info.Settings {
			if setting.Key == "GOOS" {
				return setting.Value
			}
		}
	}
	return ""
}

// A missing file inside an installation identifies a damaged installation.
func (a *App) installationAbsent(err error) bool {
	var pathErr *os.PathError
	return errors.Is(err, os.ErrNotExist) && errors.As(err, &pathErr) && pathErr.Path == filepath.Join(a.Home, "installation")
}

func (a *App) load() (manifest, string, error) {
	dir := filepath.Join(a.Home, "installation")
	if _, err := os.Lstat(dir); err != nil {
		return manifest{}, "", err
	}

	target, err := os.Readlink(filepath.Join(dir, "current"))
	if err != nil {
		return manifest{}, "", diagnostic.New("diagnostic.installation.noGeneration", "installation has no valid current generation; refusing to modify")
	}
	return a.loadGeneration(target)
}

// During a GEO switch current deliberately cannot be used as a directory.
// Recovery may load only the guarded old generation named by its journal.
func (a *App) loadGeneration(target string) (manifest, string, error) {
	dir := filepath.Join(a.Home, "installation")
	for _, p := range []string{dir, filepath.Join(dir, "generations"), filepath.Join(dir, "runtime")} {
		if err := existingDir(p); err != nil {
			return manifest{}, "", diagnostic.New("diagnostic.installation.incomplete", "installation is incomplete or unsafe: %v", err)
		}
	}
	if !generationName.MatchString(target) {
		return manifest{}, "", diagnostic.New("diagnostic.installation.generationTarget", "invalid current generation target")
	}
	if err := existingDir(filepath.Join(dir, target)); err != nil {
		return manifest{}, "", diagnostic.New("diagnostic.installation.generationUnsafe", "installation generation is incomplete or unsafe: %v", err)
	}
	if a.systemService() != nil {
		if err := trustedRootAncestors(filepath.Join(dir, target)); err != nil {
			return manifest{}, "", err
		}
		for _, path := range []string{filepath.Join(dir, "mihomo"), filepath.Join(dir, target, "config.yaml"), filepath.Join(dir, target, "manifest.json")} {
			if err := trustedRootFile(path); err != nil {
				return manifest{}, "", err
			}
		}
	}
	raw, err := store.Read(filepath.Join(dir, target, "manifest.json"))
	if err != nil {
		return manifest{}, "", diagnostic.New("diagnostic.installation.manifestUnavailable", "installation manifest is unavailable: %v", err)
	}
	var m manifest
	if json.Unmarshal(raw, &m) != nil || m.ID == "" || m.Secret == "" || m.Service != a.Name {
		return m, "", diagnostic.New("diagnostic.installation.manifestInvalid", "invalid installation manifest or service name mismatch")
	}
	record, err := service.ReadInstance(dir)
	if err != nil {
		return m, "", err
	}
	if record.ID != m.ID || record.Backend != m.Backend || (a.Service != nil && record.Backend != a.backendName()) {
		return m, "", errors.New("installation identity or core manager differs from the active generation")
	}
	if m.Mode != "" && !mihomo.ValidMode(m.Mode) {
		return m, "", diagnostic.New("diagnostic.installation.persistedMode", "invalid persisted proxy mode")
	}
	cfg, err := a.readGenerationConfig(target, m.SHA)
	if err != nil {
		return m, "", err
	}
	if err := readGenerationRecipeSource(filepath.Join(dir, target), &m, a.systemService() != nil); err != nil {
		return m, "", err
	}
	applied, err := mihomo.ReadAppliedConfig(cfg, m.Mode, m.CoreSettings)
	if err != nil {
		return m, "", err
	}
	m.proxyUsers, m.accessRules = applied.ProxyUsers, applied.AccessRules
	m.Mode, m.CoreSettings = applied.Mode, applied.General
	m.DNSOverride, err = m.DNSOverride.Normalize()
	if err != nil {
		return m, "", err
	}
	bin, _, _ := a.paths()
	info, err := os.Lstat(bin)
	if err != nil {
		return m, "", diagnostic.New("diagnostic.installation.binaryUnavailable", "installation binary is unavailable: %v", err)
	}
	if !info.Mode().IsRegular() {
		return m, "", diagnostic.New("diagnostic.installation.binaryRegular", "installed binary is not a regular file")
	}
	hash, err := fileDigest(bin)
	if err != nil {
		return m, "", err
	}
	if hash != m.BinarySHA {
		return m, "", diagnostic.New("diagnostic.installation.binaryModified", "installed binary was modified; refusing to operate")
	}
	m.Listeners.CoreOS = installedCoreOS(bin)
	if err := a.verifyLifecycle(m); err != nil {
		return m, "", err
	}
	// Validate stored connection settings without exposing credentials.
	if err := m.Listeners.Validate(m.Controller, m.Secret, m.Port); err != nil {
		return m, "", diagnostic.New("diagnostic.installation.controllerSettings", "invalid managed controller settings")
	}
	if err := a.validateTUN(m, applied.TUN); err != nil {
		return m, "", err
	}
	return m, target, nil
}

func (a *App) readGenerationConfig(target, sha string) ([]byte, error) {
	cfg, err := store.Read(filepath.Join(a.Home, "installation", target, "config.yaml"))
	if err != nil {
		return nil, diagnostic.New("diagnostic.installation.configUnavailable", "installation configuration is unavailable: %v", err)
	}
	if digest(cfg) != sha {
		return nil, diagnostic.New("diagnostic.installation.configModified", "active configuration was modified; refusing to replace user changes")
	}
	return cfg, nil
}

type generationFiles struct {
	target, manifestSHA string
	info                fs.FileInfo
	generationReceipt
}

func (a *App) createGeneration(base string, m manifest, config []byte) (generationFiles, error) {
	target := "generations/g-" + randomID()
	dir := filepath.Join(base, target)
	if err := store.Dir(filepath.Join(base, "generations")); err != nil {
		return generationFiles{}, err
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		return generationFiles{}, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return generationFiles{}, err
	}
	// Remove only files we successfully created. A failed sync can leave
	// a file of uncertain ownership, which must not be swept up recursively.
	files := map[string][]byte{}
	complete := false
	defer func() {
		if complete {
			return
		}
		if now, err := os.Lstat(dir); err != nil || !os.SameFile(now, info) {
			return
		}
		for name, content := range files {
			_ = store.Remove(filepath.Join(dir, name), content)
		}
		_ = os.Remove(dir)
	}()
	write := func(name string, content []byte) error {
		if err := store.Replace(filepath.Join(dir, name), content, nil, 0600); err != nil {
			return err
		}
		files[name] = content
		return nil
	}
	m.SHA = digest(config)
	required, err := m.expectsRecipeSource()
	if err != nil {
		return generationFiles{}, err
	}
	if required {
		if !m.Build.Recipe.validSource() {
			return generationFiles{}, missingPinnedRecipe()
		}
		if err := write(generationRecipeSourceFile, []byte(m.Build.Recipe.Source)); err != nil {
			return generationFiles{}, err
		}
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return generationFiles{}, err
	}
	if len(raw) > store.MaxReadSize {
		return generationFiles{}, diagnostic.New("diagnostic.installation.buildRecordSize", "configuration build record exceeds the managed file size limit")
	}
	if err := write("config.yaml", config); err != nil {
		return generationFiles{}, err
	}
	if err := write("manifest.json", raw); err != nil {
		return generationFiles{}, err
	}
	for _, path := range []string{base, filepath.Join(base, "generations"), dir} {
		if err := a.systemDirectory(path); err != nil {
			return generationFiles{}, err
		}
	}
	if err := a.systemFile(filepath.Join(dir, "config.yaml"), 0640); err != nil {
		return generationFiles{}, err
	}
	// Persist the new directory entry before a journal/current pointer can
	// depend on it. Syncing the generation itself does not sync its parent.
	if err := store.SyncDir(filepath.Join(base, "generations")); err != nil {
		return generationFiles{}, err
	}
	complete = true
	sum := digest(raw)
	tree := map[string]string{".": "directory", "config.yaml": "file:" + m.SHA, "manifest.json": "file:" + sum}
	if required {
		tree[generationRecipeSourceFile] = "file:" + m.Build.Recipe.Revision
	}
	result := generationFiles{target: target, manifestSHA: sum, info: info}
	result.Guard = generationTreeDigest(tree)
	if m.Build != nil {
		result.Stamp = generationStamp(dir, m.ID, target)
	}
	return result, nil
}

// existingDir is deliberately read-only. A damaged installation must not be
// repaired implicitly by a status query or mistaken for a fresh installation.
func existingDir(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return diagnostic.New("diagnostic.installation.realDirectory", "managed path is not a real directory")
	}
	return nil
}

// installationTree identifies the exact files produced before publishing an
// install. Recovery preserves the whole tree when later user changes appear.
func installationTree(base string) (map[string]string, error) {
	return installationTreeWithSocket(base, nil)
}

func installationTreeWithSocket(base string, staleSocket fs.FileInfo) (map[string]string, error) {
	root, err := openTreeRoot(base, "")
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return inspectTree(root, removalIdentity(staleSocket), nil)
}

// OpenRoot follows a symlink in its argument. Check the actual handle and
// the named directory before walking any contents.
func openTreeRoot(dir, expected string) (*os.Root, error) {
	named, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !named.IsDir() || expected != "" && removalIdentity(named) != expected {
		return nil, generationChanged()
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	info, err := root.Stat(".")
	if err != nil || !os.SameFile(info, named) {
		root.Close()
		return nil, errors.Join(err, generationChanged())
	}
	return root, nil
}

func inspectTree(root *os.Root, socket string, observed map[string]fs.FileInfo) (map[string]string, error) {
	tree := make(map[string]string)
	err := fs.WalkDir(root.FS(), ".", func(rel string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := root.Lstat(rel)
		if err != nil {
			return err
		}
		if entry.Type() != info.Mode().Type() {
			return generationChanged()
		}
		if observed != nil {
			observed[rel] = info
		}
		switch {
		case info.IsDir():
			tree[rel] = "directory"
		case info.Mode()&os.ModeSymlink != 0:
			if rel != "current" {
				return diagnostic.New("diagnostic.installation.unexpectedSymlink", "installation contains an unexpected symbolic link")
			}
			target, err := root.Readlink(rel)
			if err != nil {
				return err
			}
			if !generationName.MatchString(target) {
				return diagnostic.New("diagnostic.installation.currentTarget", "installation current target is invalid")
			}
			tree[rel] = "symlink:" + target
		case info.Mode().IsRegular():
			if info.Size() > 256<<20 {
				return diagnostic.New("diagnostic.installation.fileSize", "installation file exceeds size limit")
			}
			f, err := root.OpenFile(rel, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
			if err != nil {
				return err
			}
			defer f.Close()
			if opened, err := f.Stat(); err != nil || !os.SameFile(info, opened) {
				return errors.Join(err, generationChanged())
			}
			hash, err := hashContents(io.LimitReader(f, info.Size()+1))
			if err != nil {
				return err
			}
			if after, err := f.Stat(); err != nil || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
				return errors.Join(err, generationChanged())
			}
			tree[rel] = "file:" + hash
		case socket != "" && rel == filepath.Join("runtime", mihomo.ControlSocketName) && info.Mode()&os.ModeSocket != 0:
			if removalIdentity(info) != socket {
				return diagnostic.New("diagnostic.settings.socketOccupied", "the Unix socket path already exists and does not belong to this listener")
			}
			tree[rel] = "control socket"
		default:
			return diagnostic.New("diagnostic.installation.regularFiles", "installation contains a non-regular file")
		}
		return nil
	})
	return tree, err
}

func generationRecipeSourceInTree(tree map[string]string, dir, prefix string, m manifest, retainOrphan bool) bool {
	file := filepath.Join(prefix, generationRecipeSourceFile)
	if err := readGenerationRecipeSource(dir, &m, false); err != nil {
		return false
	}
	if m.Build == nil || m.Build.Recipe == nil {
		// Only rollback guards may retain an orphan pin without trusting it.
		// Uninstall cannot prove it owns a file without a manifest digest.
		return tree[file] == "" || (retainOrphan && m.Build == nil && profile.ValidID(m.Applied))
	}
	return tree[file] == "file:"+m.Build.Recipe.Revision
}

// generationGuard protects both settings metadata and bytes. Recovery checks
// both generations before moving the pointer, preserving any later user edits.
func (a *App) generationGuard(target string) (string, error) {
	if !generationName.MatchString(target) {
		return "", diagnostic.New("diagnostic.settings.generationInvalid", "invalid configuration generation")
	}
	dir := filepath.Join(a.Home, "installation", target)
	if err := existingDir(dir); err != nil {
		return "", err
	}
	raw, err := store.Read(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return "", err
	}
	config, err := store.Read(filepath.Join(dir, "config.yaml"))
	if err != nil {
		return "", err
	}
	var m manifest
	if json.Unmarshal(raw, &m) != nil || m.ID == "" || m.Service != a.Name || digest(config) != m.SHA {
		return "", diagnostic.New("diagnostic.settings.generationChanged", "configuration generation changed; preserving files for manual inspection")
	}
	tree, err := installationTree(dir)
	if err != nil {
		return "", err
	}
	if tree["manifest.json"] != "file:"+digest(raw) || tree["config.yaml"] != "file:"+digest(config) || !generationRecipeSourceInTree(tree, dir, "", m, true) {
		return "", diagnostic.New("diagnostic.settings.generationCheckChanged", "configuration changed while checking its generation; review again")
	}
	return generationTreeDigest(tree), nil
}

func generationTreeDigest(tree map[string]string) string {
	identity, _ := json.Marshal(tree)
	return digest(identity)
}

// Read and remove through the same directory handle. Verify every entry
// before the first unlink, then reject replacements during child-first cleanup.
func removeVerifiedFiles(dir, identity, socket string, verify func(map[string]string) error) error {
	root, err := openTreeRoot(dir, identity)
	if err != nil {
		return err
	}
	defer root.Close()
	observed := make(map[string]fs.FileInfo)
	tree, err := inspectTree(root, socket, observed)
	if err != nil {
		return err
	}
	if err := verify(tree); err != nil {
		return err
	}
	return removeObservedFiles(root, dir, observed)
}

func removeObservedFiles(root *os.Root, dir string, observed map[string]fs.FileInfo) error {
	checkRoot := func() error {
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || !os.SameFile(info, observed["."]) {
			return errors.Join(err, removalFilesChanged())
		}
		return nil
	}
	if err := checkRoot(); err != nil {
		return err
	}
	for _, name := range slices.Backward(slices.Sorted(maps.Keys(observed))) {
		if name == "." {
			continue
		}
		before := observed[name]
		now, err := root.Lstat(name)
		if err != nil || !os.SameFile(before, now) || before.Mode() != now.Mode() ||
			!now.IsDir() && (before.Size() != now.Size() || !before.ModTime().Equal(now.ModTime())) {
			return errors.Join(err, removalFilesChanged())
		}
		if err := root.Remove(name); err != nil {
			return err
		}
	}
	if err := checkRoot(); err != nil {
		return err
	}
	// Never unlink a symlink if the final name changes after the check.
	return syscall.Rmdir(dir)
}
