package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/4rji/networktap/app/internal/remote"
	"github.com/4rji/networktap/app/internal/wirelens"
)

const (
	collectTimeout = 15 * time.Second
	actionTimeout  = 3 * time.Minute
)

var refreshChoices = []int{1, 2, 5, 10, 30, 60} // Seconds

// Login is the connection form. The passwords stay in memory: only the rest
// is saved, in settings.json.
type Login struct {
	Host         string `json:"host"`
	Port         int    `json:"port"`
	User         string `json:"user"`
	Auth         string `json:"auth"`
	KeyFile      string `json:"keyFile"`
	Secret       string `json:"secret,omitempty"`
	SudoPassword string `json:"sudoPassword,omitempty"`
}

type Settings struct {
	Login    Login  `json:"login"`
	Refresh  int    `json:"refresh"`
	Language string `json:"language"` // Of the instructions
}

// Attempt is the result of Connect. HostKey is set when the user has to
// confirm the key of a new server, and NeedSudo when a password is missing.
type Attempt struct {
	Connected bool                     `json:"connected"`
	HostKey   *remote.UnknownHostError `json:"hostKey"`
	NeedSudo  bool                     `json:"needSudo"`
	Error     string                   `json:"error"`
}

// Reading is the result of Status. Retry means that the connection was lost
// and the next call tries again.
type Reading struct {
	State *wirelens.State `json:"state"`
	Error string          `json:"error"`
	Retry bool            `json:"retry"`
}

// App has the methods that the page calls.
type App struct {
	ctx context.Context

	mu     sync.Mutex // One operation on the server at a time
	config remote.Config
	client *remote.Client
	server *wirelens.Server
	live   context.Context // Until Disconnect

	settings sync.Mutex
	session  task
	download task
}

// task is something that another call can cancel.
type task struct {
	sync.Mutex
	cancel context.CancelFunc
}

func (t *task) start(parent context.Context) context.Context {
	t.stop()
	t.Lock()
	defer t.Unlock()
	ctx, cancel := context.WithCancel(parent)
	t.cancel = cancel
	return ctx
}

func (t *task) stop() {
	t.Lock()
	defer t.Unlock()
	if t.cancel != nil {
		t.cancel()
	}
}

func (a *App) startup(ctx context.Context) { a.ctx = ctx }

func (a *App) shutdown(context.Context) { a.Disconnect() }

// ---------------------------------------------------------------- settings

func settingsFile() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "WireLens", "settings.json"), err
}

// Settings returns what the last session saved.
func (a *App) Settings() Settings {
	s := Settings{Login: Login{Auth: remote.AuthAuto}}
	if file, err := settingsFile(); err == nil {
		if data, err := os.ReadFile(file); err == nil {
			_ = json.Unmarshal(data, &s) // A damaged file is the same as none
		}
	}
	if !slices.Contains(refreshChoices, s.Refresh) {
		s.Refresh = 5
	}
	if s.Language != wirelens.Spanish {
		s.Language = wirelens.English
	}
	return s
}

func (a *App) save(change func(*Settings)) error {
	a.settings.Lock()
	defer a.settings.Unlock()
	s := a.Settings()
	change(&s)
	s.Login.Secret, s.Login.SudoPassword = "", ""
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	file, err := settingsFile()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	return os.WriteFile(file, data, 0o600)
}

func (a *App) RefreshChoices() []int { return refreshChoices }

func (a *App) SetRefresh(seconds int) error {
	if !slices.Contains(refreshChoices, seconds) {
		return errors.New("unknown refresh time")
	}
	return a.save(func(s *Settings) { s.Refresh = seconds })
}

func (a *App) SetLanguage(language string) error {
	return a.save(func(s *Settings) { s.Language = language })
}

// ChooseKey asks for a private key file.
func (a *App) ChooseKey() (string, error) {
	home, _ := os.UserHomeDir()
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Choose a private key", DefaultDirectory: filepath.Join(home, ".ssh"), ShowHiddenFiles: true,
	})
}

// ---------------------------------------------------------------- connection

// Connect logs in. trust is the fingerprint that the user accepted, if any.
func (a *App) Connect(login Login, trust string) Attempt {
	a.Disconnect()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.live = a.session.start(a.ctx)
	login.Host, login.User = strings.TrimSpace(login.Host), strings.TrimSpace(login.User)
	config := remote.Config{Host: login.Host, Port: login.Port, User: login.User, Auth: login.Auth,
		KeyFile: login.KeyFile, Secret: login.Secret, SudoPassword: login.SudoPassword}

	client, err := remote.Dial(a.live, config, trust)
	if hostKey, ok := errors.AsType[*remote.UnknownHostError](err); ok {
		return Attempt{HostKey: hostKey}
	}
	if err != nil {
		_, sudo := errors.AsType[*remote.SudoError](err)
		return Attempt{Error: err.Error(), NeedSudo: sudo}
	}
	a.config, a.client, a.server = config, client, wirelens.New(client)
	if err := a.save(func(s *Settings) { s.Login = login }); err != nil {
		runtime.LogWarning(a.ctx, "settings not saved: "+err.Error())
	}
	return Attempt{Connected: true}
}

// Disconnect also cancels what is running, so it does not wait for a server
// that does not answer.
func (a *App) Disconnect() {
	a.session.stop()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.disconnect()
	a.config = remote.Config{} // Forget the passwords
}

func (a *App) disconnect() {
	if a.client != nil {
		a.client.Close()
	}
	a.client, a.server = nil, nil
}

// use runs an operation on the server, and connects again if it was lost.
func (a *App) use(timeout time.Duration, operation func(context.Context, *wirelens.Server) error) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.config.Host == "" {
		return errors.New("Not connected")
	}
	ctx, cancel := context.WithTimeout(a.live, timeout)
	defer cancel()
	if a.client == nil {
		client, err := remote.Dial(ctx, a.config, "")
		if err != nil {
			return err
		}
		a.client, a.server = client, wirelens.New(client)
	}
	err := operation(ctx, a.server)
	if errors.Is(err, remote.ErrDisconnected) {
		a.disconnect()
	}
	return err
}

// ---------------------------------------------------------------- dashboard

func (a *App) Status() Reading {
	var reading Reading
	err := a.use(collectTimeout, func(ctx context.Context, s *wirelens.Server) (err error) {
		reading.State, err = s.Collect(ctx)
		return err
	})
	if err != nil {
		reading.Error, reading.Retry = err.Error(), !final(err)
	}
	return reading
}

// final errors do not go away by connecting again, and repeating them would
// make the server block this computer.
func final(err error) bool {
	_, login := errors.AsType[*remote.LoginError](err)
	_, sudo := errors.AsType[*remote.SudoError](err)
	_, changed := errors.AsType[*remote.HostChangedError](err)
	_, unknown := errors.AsType[*remote.UnknownHostError](err)
	return login || sudo || changed || unknown
}

// Switch turns a service on or off.
func (a *App) Switch(key string, on bool) error {
	return a.use(actionTimeout, func(ctx context.Context, s *wirelens.Server) error { return s.Set(ctx, key, on) })
}

// StartAll turns on every service.
func (a *App) StartAll() error {
	return a.use(actionTimeout, func(ctx context.Context, s *wirelens.Server) error { return s.StartAll(ctx) })
}

// Archive returns the name of the new folder.
func (a *App) Archive() (folder string, err error) {
	err = a.use(actionTimeout, func(ctx context.Context, s *wirelens.Server) (err error) {
		folder, err = s.Archive(ctx)
		return err
	})
	return folder, err
}

func (a *App) Captures() (files []wirelens.Capture, err error) {
	err = a.use(collectTimeout, func(ctx context.Context, s *wirelens.Server) (err error) {
		files, err = s.Captures(ctx)
		return err
	})
	return files, err
}

func (a *App) Commands(file, language string) wirelens.Guide {
	return wirelens.Commands(file, language)
}

func (a *App) Analyzer(language string) wirelens.Guide { return wirelens.Analyzer(language) }

// ---------------------------------------------------------------- downloads

// Progress is sent to the page with the "download" event.
type Progress struct {
	Done  int64 `json:"done"`
	Total int64 `json:"total"`
}

// Download copies a capture to this computer. It returns where it was saved,
// or nothing if the user cancelled.
func (a *App) Download(file string) (string, error) {
	if filepath.Clean(file) != file || !strings.HasPrefix(file, wirelens.CaptureDir+"/") && !strings.HasPrefix(file, wirelens.ArchiveDir+"/") {
		return "", errors.New("this is not a capture")
	}
	a.mu.Lock()
	config, live := a.config, a.live
	a.mu.Unlock()
	if config.Host == "" {
		return "", errors.New("Not connected")
	}
	target, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title: "Save capture", DefaultFilename: filepath.Base(file), CanCreateDirectories: true,
	})
	if err != nil || target == "" {
		return "", err
	}

	ctx := a.download.start(live)
	defer a.download.stop()
	// Its own connection, so a big file does not delay the dashboard
	client, err := remote.Dial(ctx, config, "")
	if ctx.Err() != nil {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer client.Close()
	err = save(target, func(f *os.File) error {
		var last time.Time
		return client.Download(ctx, file, f, func(done, total int64) {
			if done == total || time.Since(last) > 100*time.Millisecond {
				last = time.Now()
				runtime.EventsEmit(a.ctx, "download", Progress{done, total})
			}
		})
	})
	if errors.Is(err, context.Canceled) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return target, nil
}

func (a *App) CancelDownload() { a.download.stop() }

// save creates the file and deletes it if it could not be completed.
func save(target string, write func(*os.File) error) error {
	f, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600) // Captures can hold passwords
	if err != nil {
		return err
	}
	if err := errors.Join(write(f), f.Close()); err != nil {
		os.Remove(target)
		return err
	}
	return nil
}
