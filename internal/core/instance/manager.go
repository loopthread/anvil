package instance

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/loopthread/anvil/internal/core/config"
	"github.com/loopthread/anvil/internal/core/jarcache"
	"github.com/loopthread/anvil/internal/core/java"
	"github.com/loopthread/anvil/internal/core/progress"
	"github.com/loopthread/anvil/internal/core/rcon"
	"github.com/loopthread/anvil/internal/core/serverproc"

	"github.com/google/uuid"
)

type CreateRequest struct {
	Name              string
	MCVersion         string
	Loader            LoaderKind
	LoaderVersion     string
	Port              int
	MemoryMB          int
	SkipServerInstall bool
	AcceptEULA        bool
	// DisableRCON turns off the instance's RCON console; the zero value keeps
	// the default, which is enabled.
	DisableRCON        bool
	ModpackID          string
	ModpackVersion     string
	ModpackName        string
	ModpackVersionName string
}

type Manager struct {
	Paths    config.Paths
	DB       *sql.DB
	Java     *java.Manager
	Proc     *serverproc.Manager
	Progress *progress.Manager
	// Cache shares downloaded server jars and installers; nil disables it.
	Cache *jarcache.Cache
}

func NewManager(paths config.Paths, db *sql.DB, j *java.Manager, p *serverproc.Manager, prog *progress.Manager, cache *jarcache.Cache) *Manager {
	return &Manager{Paths: paths, DB: db, Java: j, Proc: p, Progress: prog, Cache: cache}
}

func (m *Manager) Repo() *Repository { return NewRepository(m.DB) }

func (m *Manager) List() ([]Instance, error) { return m.Repo().List() }

func (m *Manager) Get(id string) (Instance, error) {
	in, err := m.Repo().Get(id)
	if err != nil {
		return in, err
	}
	in.Paths = m.Paths
	return in, nil
}

func (m *Manager) Delete(id string, deleteFiles bool) (err error) {
	in, err := m.Get(id)
	if err != nil {
		return err
	}
	task := m.Progress.Start(context.Background(), progress.KindInstanceDelete, "Deleting “"+in.Name+"”", id)
	task.Cancelable(false)
	defer func() { task.End(err) }()
	if m.Proc.IsRunning(id) {
		task.Stage("Stopping the server")
		// Refuse to delete a running server's files. If the process exited on
		// its own while stopping, the "not running" error is harmless.
		if err := m.stop(id, task); err != nil && m.Proc.IsRunning(id) {
			return err
		}
	}
	if deleteFiles {
		task.Stage("Deleting server files")
		if err := progress.RemoveAll(task.Ctx(context.Background()), filepath.Join(m.Paths.Instances, in.ID), task); err != nil {
			return err
		}
	}
	task.Stage("Removing the instance")
	return m.Repo().Delete(id)
}

func (m *Manager) Create(ctx context.Context, req CreateRequest) (Instance, error) {
	return m.CreateWith(ctx, req, nil)
}

// CreateWith creates an instance, reporting into parent when given (a modpack
// install already owns a task). It starts its own task when parent is nil.
func (m *Manager) CreateWith(ctx context.Context, req CreateRequest, parent *progress.Task) (in Instance, err error) {
	if req.Name == "" {
		return Instance{}, fmt.Errorf("name required")
	}
	if req.MCVersion == "" {
		return Instance{}, fmt.Errorf("mc version required")
	}
	if req.Loader == "" {
		req.Loader = LoaderVanilla
	}
	if req.Port == 0 {
		req.Port = 25565
	}
	// RCON conventionally listens 10 ports above the game port.
	if req.Port < 1 || req.Port > 65525 {
		return Instance{}, fmt.Errorf("port must be between 1 and 65525")
	}
	if req.MemoryMB == 0 {
		req.MemoryMB = 2048
	}
	if req.MemoryMB < 0 {
		return Instance{}, fmt.Errorf("memory must be positive")
	}
	switch req.Loader {
	case LoaderVanilla, LoaderFabric, LoaderQuilt, LoaderForge, LoaderNeoForge:
	default:
		return Instance{}, fmt.Errorf("unsupported loader %q (supported: vanilla, fabric, quilt, forge, neoforge)", req.Loader)
	}
	if err := m.checkPortConflict(req.Port, req.Port+10); err != nil {
		return Instance{}, err
	}

	task := parent
	if task == nil {
		task = m.Progress.Start(ctx, progress.KindInstanceCreate, "Creating instance “"+req.Name+"”", "")
		defer func() { task.End(err) }()
	} else {
		task.Detail("Creating instance “" + req.Name + "”")
	}
	ctx = task.Ctx(ctx)

	id := slug(req.Name)
	if id == "" {
		id = uuid.NewString()[:8]
	}
	// ensure unique
	if _, err := m.Repo().Get(id); err == nil {
		id = id + "-" + uuid.NewString()[:4]
	}

	instDir := filepath.Join(m.Paths.Instances, id)
	serverDir := filepath.Join(instDir, "server")
	_, statErr := os.Stat(instDir)
	dirExisted := statErr == nil
	if err := os.MkdirAll(serverDir, 0o755); err != nil {
		return Instance{}, err
	}
	// Remove the half-created instance directory if anything below fails.
	created := false
	defer func() {
		if !created && !dirExisted {
			_ = os.RemoveAll(instDir)
		}
	}()

	major := ResolveRequiredJava(ctx, req.MCVersion)
	rt, err := m.Java.EnsureWith(ctx, major, task)
	if err != nil {
		return Instance{}, fmt.Errorf("java ensure: %w", err)
	}

	// resolve loader version
	lv, err := ResolveLoaderVersion(ctx, req.Loader, req.MCVersion, req.LoaderVersion)
	if err != nil {
		return Instance{}, err
	}

	if !req.SkipServerInstall {
		if err := InstallServer(ctx, m.Cache, req.Loader, serverDir, req.MCVersion, lv, rt, task); err != nil {
			return Instance{}, fmt.Errorf("install server: %w", err)
		}
	}

	rconPass, err := randomString(16)
	if err != nil {
		return Instance{}, err
	}
	in = Instance{
		ID:                 id,
		Name:               req.Name,
		MCVersion:          req.MCVersion,
		Loader:             req.Loader,
		LoaderVersion:      lv,
		JavaID:             rt.ID,
		Port:               req.Port,
		RCONPort:           req.Port + 10, // RCON conventionally sits 10 above the game port (25565 -> 25575)
		RCONPassword:       rconPass,
		RCONEnabled:        !req.DisableRCON,
		MemoryMB:           req.MemoryMB,
		BackupKeep:         DefaultBackupKeep,
		ModpackID:          req.ModpackID,
		ModpackVersion:     req.ModpackVersion,
		ModpackName:        req.ModpackName,
		ModpackVersionName: req.ModpackVersionName,
		CreatedAt:          time.Now().UTC(),
		UpdatedAt:          time.Now().UTC(),
	}
	// Acceptance is only ever recorded because the caller said the operator
	// accepted it; Anvil never assumes consent.
	if req.AcceptEULA {
		in.EULAAcceptedAt = time.Now().UTC().Truncate(time.Second)
	}
	if err := m.Repo().Create(in); err != nil {
		return Instance{}, err
	}
	// Write the on-disk configuration; if it fails the instance would be
	// half-created, so drop the record and let the deferred cleanup remove
	// the directory.
	if err := WriteServerProperties(serverDir, in); err != nil {
		_ = m.Repo().Delete(in.ID)
		return Instance{}, fmt.Errorf("write server.properties: %w", err)
	}
	// eula.txt states the operator's decision explicitly instead of leaving
	// the server to prompt for it on a first run Anvil would not survive.
	if err := WriteEULA(serverDir, !in.EULAAcceptedAt.IsZero()); err != nil {
		_ = m.Repo().Delete(in.ID)
		return Instance{}, fmt.Errorf("write eula.txt: %w", err)
	}
	if err := WriteInstanceToml(filepath.Join(instDir, "instance.toml"), in); err != nil {
		_ = m.Repo().Delete(in.ID)
		return Instance{}, fmt.Errorf("write instance.toml: %w", err)
	}
	in.Paths = m.Paths
	created = true
	task.SetInstanceID(in.ID)
	return in, nil
}

// checkPortConflict rejects a game/RCON port pair another instance already
// occupies. RCON listens 10 above the game port, so either port of one
// instance can collide with either port of another.
func (m *Manager) checkPortConflict(gamePort, rconPort int) error {
	instances, err := m.List()
	if err != nil {
		return err
	}
	for _, other := range instances {
		if other.Port == gamePort || other.RCONPort == gamePort {
			return fmt.Errorf("port %d is already used by instance %q", gamePort, other.Name)
		}
		if other.Port == rconPort || other.RCONPort == rconPort {
			return fmt.Errorf("RCON port %d is already used by instance %q", rconPort, other.Name)
		}
	}
	return nil
}

// ensureEULA reports whether the operator accepted the Minecraft EULA, and
// records it when the acceptance exists only in eula.txt (a hand-edited file,
// or one written by an older build). Anvil never assumes consent on its own.
func (m *Manager) ensureEULA(in Instance, serverDir string) error {
	if !in.EULAAcceptedAt.IsZero() {
		return nil
	}
	if !EULAFileAccepted(serverDir) {
		return fmt.Errorf("%w: accept it for this instance (in Anvil, or with `anvil instance accept-eula %s`) before starting; see %s", ErrEULANotAccepted, in.ID, EULAURL)
	}
	return m.Repo().AcceptEULA(in.ID, time.Now().UTC().Truncate(time.Second))
}

// AcceptEULA records that the operator accepted the Minecraft EULA for an
// instance and writes eula.txt, which is what the server itself checks. It is
// idempotent: the original acceptance time is kept.
func (m *Manager) AcceptEULA(id string) (Instance, error) {
	in, err := m.Get(id)
	if err != nil {
		return Instance{}, err
	}
	if !in.EULAAcceptedAt.IsZero() {
		return in, nil
	}
	serverDir := filepath.Join(m.Paths.Instances, id, "server")
	if err := os.MkdirAll(serverDir, 0o755); err != nil {
		return Instance{}, err
	}
	if err := WriteEULA(serverDir, true); err != nil {
		return Instance{}, fmt.Errorf("write eula.txt: %w", err)
	}
	accepted := time.Now().UTC().Truncate(time.Second)
	if err := m.Repo().AcceptEULA(id, accepted); err != nil {
		return Instance{}, err
	}
	in.EULAAcceptedAt = accepted
	in.UpdatedAt = accepted
	return in, nil
}

func (m *Manager) Start(ctx context.Context, id string) error {
	in, err := m.Get(id)
	if err != nil {
		return err
	}
	serverDir := filepath.Join(m.Paths.Instances, id, "server")
	if err := m.ensureEULA(in, serverDir); err != nil {
		return err
	}
	rt, err := m.javaRuntime(in.JavaID)
	if err != nil {
		return err
	}
	spec := serverproc.StartSpec{
		InstanceID: id,
		WorkDir:    serverDir,
		RCONPort:   in.RCONPort,
		RCONPass:   in.RCONPassword,
	}
	switch in.Loader {
	case LoaderVanilla:
		if err := requireServerFile(serverDir, "server.jar"); err != nil {
			return err
		}
		spec.JavaPath = m.Java.JavaBinary(rt)
		spec.Args = []string{"-Xmx" + strconv.Itoa(in.MemoryMB) + "M", "-jar", "server.jar", "nogui"}
	case LoaderFabric:
		if err := requireServerFile(serverDir, "fabric-server-launch.jar"); err != nil {
			return err
		}
		spec.JavaPath = m.Java.JavaBinary(rt)
		spec.Args = []string{"-Xmx" + strconv.Itoa(in.MemoryMB) + "M", "-jar", "fabric-server-launch.jar", "nogui"}
	case LoaderQuilt:
		if err := requireServerFile(serverDir, "quilt-server-launch.jar"); err != nil {
			return err
		}
		spec.JavaPath = m.Java.JavaBinary(rt)
		spec.Args = []string{"-Xmx" + strconv.Itoa(in.MemoryMB) + "M", "-jar", "quilt-server-launch.jar", "nogui"}
	case LoaderForge, LoaderNeoForge:
		// Prefer the generated args file over the run script: it lets Anvil
		// use its own Java runtime, honor the memory setting and pass nogui,
		// and avoids the script's trailing "pause" keeping the process alive.
		if argsFile := loaderArgsFile(serverDir); argsFile != "" {
			args, err := readArgsFile(argsFile)
			if err != nil {
				return err
			}
			spec.JavaPath = m.Java.JavaBinary(rt)
			spec.Args = append([]string{"-Xmx" + strconv.Itoa(in.MemoryMB) + "M"}, args...)
			spec.Args = append(spec.Args, "nogui")
			break
		}
		script := runtimeScript(serverDir)
		if script != "" {
			if strings.HasSuffix(strings.ToLower(script), ".bat") {
				spec.Command = []string{"cmd", "/c", script}
			} else {
				spec.Command = []string{"sh", script}
			}
		} else {
			if err := requireServerFile(serverDir, "server.jar"); err != nil {
				return err
			}
			spec.JavaPath = m.Java.JavaBinary(rt)
			spec.Args = []string{"-Xmx" + strconv.Itoa(in.MemoryMB) + "M", "-jar", "server.jar", "nogui"}
		}
	}
	return m.Proc.Start(ctx, spec)
}

// requireServerFile gives a clear error when an instance is started before its
// server files were installed.
func requireServerFile(serverDir, name string) error {
	if _, err := os.Stat(filepath.Join(serverDir, name)); err != nil {
		return fmt.Errorf("%s is missing; reinstall the server files: %w", name, err)
	}
	return nil
}

// Stop stops a running server. When the server was started by another Anvil
// process, it is asked to shut down cleanly over RCON first, since this
// process has no stdin handle to it.
func (m *Manager) Stop(id string) (err error) {
	if !m.Proc.IsRunning(id) {
		return fmt.Errorf("instance %s is not running", id)
	}
	title := "Stopping server"
	if in, gerr := m.Get(id); gerr == nil {
		title = "Stopping “" + in.Name + "”"
	}
	task := m.Progress.Start(context.Background(), progress.KindServerStop, title, id)
	task.Cancelable(false)
	defer func() { task.End(err) }()
	return m.stop(id, task)
}

func (m *Manager) stop(id string, task *progress.Task) error {
	if m.Proc.HasLocal(id) {
		task.Stage("Waiting for the server to shut down")
		return m.Proc.Stop(id)
	}
	// Ask the owning server to shut down cleanly over RCON. Only wait for it
	// when the request actually reached the server. Without RCON the owning
	// process is signalled instead, which makes Java save and exit on Unix.
	enabled := false
	if in, err := m.Get(id); err == nil {
		enabled = in.RCONEnabled
	}
	if enabled {
		task.Stage("Asking the server to shut down")
		if _, err := m.RCONCommand(id, "stop"); err == nil {
			task.Stage("Waiting for the server to shut down")
			if m.Proc.WaitStopped(id, 30*time.Second) {
				return nil
			}
		}
	}
	task.Stage("Stopping the server")
	return m.Proc.Stop(id)
}

func (m *Manager) Restart(ctx context.Context, id string) error {
	if m.Proc.IsRunning(id) {
		if err := m.Stop(id); err != nil {
			return err
		}
	}
	return m.Start(ctx, id)
}

func (m *Manager) SendCommand(id, cmd string) error {
	in, err := m.Get(id)
	if err != nil {
		return err
	}
	// Prefer the stdin of a server this process owns: the server echoes the
	// command and its result to the console log. RCON is the fallback for a
	// server started by another Anvil process, which has no stdin handle here.
	if m.Proc.HasLocal(id) {
		if err := m.Proc.SendCommand(id, cmd); err == nil {
			return nil
		}
	}
	if !in.RCONEnabled {
		return fmt.Errorf("%w: enable it to send commands to a server Anvil did not start", ErrRCONDisabled)
	}
	if c, err := m.rconClient(id); err == nil {
		defer c.Close()
		_, err := c.Command(cmd)
		return err
	}
	return m.Proc.SendCommand(id, cmd)
}

func (m *Manager) Logs(id string, n int) []string { return m.Proc.Logs(id, n) }

// LogFilePath returns the persisted console log for an instance, if any.
func (m *Manager) LogFilePath(id string) string { return m.Proc.LogFilePath(id) }

func (m *Manager) Status(id string) serverproc.ProcessInfo { return m.Proc.Status(id) }

func (m *Manager) Stats(id string) map[string]any { return m.Proc.Stats(id) }

// ---- RCON helpers (player management) ----

// ErrRCONDisabled is returned when an operation needs the instance's RCON
// console, which its operator turned off.
var ErrRCONDisabled = errors.New("RCON is disabled for this instance")

type PlayerList struct {
	Online  int      `json:"online"`
	Max     int      `json:"max"`
	Players []string `json:"players"`
	Raw     string   `json:"raw"`
}

func (m *Manager) rconClient(id string) (*rcon.Client, error) {
	in, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	if !in.RCONEnabled {
		return nil, ErrRCONDisabled
	}
	return rcon.Dial(fmt.Sprintf("127.0.0.1:%d", in.RCONPort), in.RCONPassword, 5*time.Second)
}

func (m *Manager) Players(id string) (PlayerList, error) {
	c, err := m.rconClient(id)
	if err != nil {
		return PlayerList{}, err
	}
	defer c.Close()
	raw, err := c.Command("list")
	if err != nil {
		return PlayerList{}, err
	}
	return parsePlayerList(raw), nil
}

var playerListRe = regexp.MustCompile(`There are (\d+) of (?:a max of )?(\d+) players online:?`)

// parsePlayerList parses the vanilla "list" response, which has changed shape
// between versions: "There are 2 of 20 players online: a, b" and, since 1.21,
// "There are 2 of a max of 20 players online: a, b".
func parsePlayerList(raw string) PlayerList {
	pl := PlayerList{Raw: raw, Players: []string{}}
	if match := playerListRe.FindStringSubmatch(raw); match != nil {
		pl.Online, _ = strconv.Atoi(match[1])
		pl.Max, _ = strconv.Atoi(match[2])
	}
	if idx := strings.Index(raw, ":"); idx >= 0 && idx+1 < len(raw) {
		names := strings.TrimSpace(raw[idx+1:])
		if names != "" {
			for _, n := range strings.Split(names, ",") {
				n = strings.TrimSpace(n)
				if n != "" {
					pl.Players = append(pl.Players, n)
				}
			}
		}
	}
	return pl
}

func (m *Manager) RCONCommand(id, cmd string) (string, error) {
	c, err := m.rconClient(id)
	if err != nil {
		return "", err
	}
	defer c.Close()
	return c.Command(cmd)
}

func (m *Manager) Kick(id, player, reason string) error {
	cmd := "kick " + player
	if reason != "" {
		cmd += " " + reason
	}
	_, err := m.RCONCommand(id, cmd)
	return err
}

func (m *Manager) Ban(id, player, reason string) error {
	cmd := "ban " + player
	if reason != "" {
		cmd += " " + reason
	}
	_, err := m.RCONCommand(id, cmd)
	return err
}

func (m *Manager) Pardon(id, player string) error {
	_, err := m.RCONCommand(id, "pardon "+player)
	return err
}

func (m *Manager) Op(id, player string) error {
	_, err := m.RCONCommand(id, "op "+player)
	return err
}

func (m *Manager) Deop(id, player string) error {
	_, err := m.RCONCommand(id, "deop "+player)
	return err
}

func (m *Manager) WhitelistAdd(id, player string) error {
	_, err := m.RCONCommand(id, "whitelist add "+player)
	return err
}

func (m *Manager) WhitelistRemove(id, player string) error {
	_, err := m.RCONCommand(id, "whitelist remove "+player)
	return err
}

func (m *Manager) WhitelistList(id string) (string, error) {
	return m.RCONCommand(id, "whitelist list")
}

func (m *Manager) WhitelistOn(id string) error {
	_, err := m.RCONCommand(id, "whitelist on")
	return err
}

func (m *Manager) WhitelistOff(id string) error {
	_, err := m.RCONCommand(id, "whitelist off")
	return err
}

func (m *Manager) SaveAll(id string) error {
	_, err := m.RCONCommand(id, "save-all")
	return err
}

func (m *Manager) Say(id, msg string) error {
	_, err := m.RCONCommand(id, "say "+msg)
	return err
}

// ---- Log search ----

func (m *Manager) LogsFiltered(id, query string, n int) []string {
	logs := m.Logs(id, n)
	if strings.TrimSpace(query) == "" {
		return logs
	}
	q := strings.ToLower(query)
	var out []string
	for _, l := range logs {
		if strings.Contains(strings.ToLower(l), q) {
			out = append(out, l)
		}
	}
	return out
}

// ---- Backup interval ----

func (m *Manager) SetBackupInterval(id string, hours int) error {
	if hours < 0 {
		hours = 0
	}
	return m.Repo().SetBackupInterval(id, hours)
}

// SetBackupKeep records how many backups retention keeps for an instance.
// Negative values are treated as "keep everything".
func (m *Manager) SetBackupKeep(id string, keep int) error {
	if keep < 0 {
		keep = 0
	}
	return m.Repo().SetBackupKeep(id, keep)
}

// SetRCONEnabled turns the instance's RCON console on or off. The managed
// server.properties key is rewritten, so the change applies the next time the
// server starts.
func (m *Manager) SetRCONEnabled(id string, enabled bool) (Instance, error) {
	in, err := m.Get(id)
	if err != nil {
		return Instance{}, err
	}
	if in.RCONEnabled == enabled {
		return in, nil
	}
	in.RCONEnabled = enabled
	// Write the file first: if that fails, the record still describes the
	// server.properties that is actually on disk.
	serverDir := filepath.Join(m.Paths.Instances, id, "server")
	if _, statErr := os.Stat(serverDir); statErr == nil {
		if err := WriteServerProperties(serverDir, in); err != nil {
			return Instance{}, fmt.Errorf("write server.properties: %w", err)
		}
	}
	if err := m.Repo().SetRCONEnabled(id, enabled); err != nil {
		return Instance{}, err
	}
	in.UpdatedAt = time.Now().UTC()
	return in, nil
}

// ---- Crash reports ----

func (m *Manager) CrashReports(id string) ([]string, error) {
	serverDir := filepath.Join(m.Paths.Instances, id, "server")
	entries, err := os.ReadDir(serverDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if strings.HasPrefix(e.Name(), "crash-") && strings.HasSuffix(e.Name(), ".log") {
			out = append(out, filepath.Join(serverDir, e.Name()))
		}
	}
	sort.Strings(out)
	return out, nil
}

// CrashReportContent returns the contents of one of the instance's crash reports.
func (m *Manager) CrashReportContent(id, path string) (string, error) {
	reports, err := m.CrashReports(id)
	if err != nil {
		return "", err
	}
	allowed := false
	for _, r := range reports {
		if r == path {
			allowed = true
			break
		}
	}
	if !allowed {
		return "", fmt.Errorf("crash report not found")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (m *Manager) javaRuntime(id string) (java.Runtime, error) {
	rts, err := m.Java.List()
	if err != nil {
		return java.Runtime{}, err
	}
	for _, r := range rts {
		if r.ID == id {
			return r, nil
		}
	}
	return java.Runtime{}, fmt.Errorf("java runtime %s not found", id)
}

// RequiredJava maps MC version to required Java major. It is a fallback for
// when Mojang's version metadata cannot be fetched (see ResolveRequiredJava).
func RequiredJava(mcVersion string) int {
	v := strings.TrimSpace(mcVersion)
	if cmpVersion(v, "1.17") < 0 {
		return 8
	}
	// Year-based versions (26.x and later) require Java 25.
	if cmpVersion(v, "26") >= 0 {
		return 25
	}
	if cmpVersion(v, "1.20.5") < 0 {
		return 17
	}
	return 21
}

func cmpVersion(a, b string) int {
	pa := strings.Split(a, ".")
	pb := strings.Split(b, ".")
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		va, vb := 0, 0
		if i < len(pa) {
			va = leadingInt(pa[i])
		}
		if i < len(pb) {
			vb = leadingInt(pb[i])
		}
		if va != vb {
			if va < vb {
				return -1
			}
			return 1
		}
	}
	return 0
}

// leadingInt parses the number a version component starts with, so suffixed
// components like "1-47" (a legacy NeoForge version) compare sensibly.
func leadingInt(s string) int {
	n := 0
	for i := 0; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
		n = n*10 + int(s[i]-'0')
	}
	return n
}
