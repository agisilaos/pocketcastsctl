package app

import (
	"context"
	"os/exec"
	"strings"
	"sync"
	"time"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/browsercontrol"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/localplayback"
	"pocketcastsctl/internal/upnextcache"
	"pocketcastsctl/internal/upnextretry"
)

// Runtime supplies the command's credential store, tool lookup and browser adapter to
// verification and dashboard reads. Its zero value uses platform defaults.
type Runtime struct {
	Store            authn.Store
	LookPath         func(string) (string, error)
	NewWebController func(browsercontrol.Options) (*browsercontrol.Controller, error)
}

type NowOptions struct {
	VerifyAuth bool
}

type nowCollectorFuncs struct {
	web   func(context.Context) NowWebPlaybackSnapshot
	local func(context.Context) (NowLocalStatus, []string)
	api   func(context.Context) (NowAuthStatus, NowQueueStatus, error)
}

// NowActionPrefix is the canonical command prefix in dashboard reports.
const NowActionPrefix = "pocketcastsctl "

type NowSnapshot struct {
	GeneratedAt time.Time              `json:"generated_at"`
	Web         NowWebPlaybackSnapshot `json:"web"`
	Local       NowLocalStatus         `json:"local"`
	Queue       NowQueueStatus         `json:"queue"`
	Auth        NowAuthStatus          `json:"auth"`
	Actions     []string               `json:"actions"`
	Warnings    []string               `json:"warnings,omitempty"`
	Meta        map[string]string      `json:"meta,omitempty"`
}

type NowWebPlaybackSnapshot struct {
	State browsercontrol.PlaybackState `json:"status"`
	browsercontrol.PlaybackDetails
	Error string `json:"error,omitempty"`
}

type LocalState string

const (
	LocalPlaying LocalState = LocalState(localplayback.StatusPlaying)
	LocalPaused  LocalState = LocalState(localplayback.StatusPaused)
	LocalStopped LocalState = LocalState(localplayback.StatusStopped)
	LocalError   LocalState = "error"
)

type NowLocalStatus struct {
	Status LocalState `json:"status"`
	Title  string     `json:"title,omitempty"`
	Error  string     `json:"error,omitempty"`
}

type QueueState string

const (
	QueueReady        QueueState = "ready"
	QueueEmpty        QueueState = "empty"
	QueueUnauthorized QueueState = "unauthorized"
	QueueUnavailable  QueueState = "unavailable"
)

func (s QueueState) Known() bool { return s == QueueReady || s == QueueEmpty }

type NowQueueStatus struct {
	Status          QueueState `json:"status"`
	Total           int        `json:"total"`
	NextTitle       string     `json:"next_title,omitempty"`
	InProgressCount int        `json:"in_progress_count"`
	Error           string     `json:"error,omitempty"`
}

type AuthState string

const (
	AuthMissing      AuthState = "missing"     // No configured credential.
	AuthUnavailable  AuthState = "unavailable" // Credential lookup failed or was cancelled.
	AuthConfigured   AuthState = "configured"
	AuthVerified     AuthState = "verified"
	AuthUnauthorized AuthState = "unauthorized"
	AuthUnverified   AuthState = "unverified" // Loaded, but verification was inconclusive.
)

type NowAuthStatus struct {
	Status              AuthState    `json:"status"`
	AuthorizationExists bool         `json:"authorization_present"`
	Source              authn.Source `json:"source,omitempty"`
	Method              string       `json:"method,omitempty"`
	TokenExpiryKnown    bool         `json:"token_expiry_known"`
	TokenExpiryUnix     int64        `json:"token_expiry_unix,omitempty"`
	Error               string       `json:"error,omitempty"`
}

func (r Runtime) CollectNowSnapshot(ctx context.Context, cfg config.Config, opts NowOptions) NowSnapshot {
	snapshot, _ := r.collectNow(ctx, cfg, opts)
	return snapshot
}

// CollectLiveNowSnapshot keeps the typed API failure available to the watch
// scheduler without putting transport details in the display snapshot.
func (r Runtime) CollectLiveNowSnapshot(ctx context.Context, cfg config.Config, opts NowOptions) (NowSnapshot, error) {
	return r.collectNow(upnextcache.Live(ctx), cfg, opts)
}

func (r Runtime) collectNow(ctx context.Context, cfg config.Config, opts NowOptions) (NowSnapshot, error) {
	return collectNowSnapshot(ctx, config.Path(), nowCollectorFuncs{
		web: func(ctx context.Context) NowWebPlaybackSnapshot {
			return r.collectWebPlaybackSnapshot(ctx, cfg)
		},
		local: collectLocalStatus,
		api: func(ctx context.Context) (NowAuthStatus, NowQueueStatus, error) {
			result := probeNowAPI(ctx, cfg, opts, authn.ManagerOptions{Store: r.Store})
			auth, queue := result.nowStatus(opts)
			return auth, queue, result.err
		},
	})
}

func collectNowSnapshot(ctx context.Context, configPath string, collectors nowCollectorFuncs) (NowSnapshot, error) {
	generatedAt := time.Now()
	var web NowWebPlaybackSnapshot
	var local NowLocalStatus
	var localWarnings []string
	var wg sync.WaitGroup
	wg.Go(func() {
		web = collectors.web(ctx)
	})
	wg.Go(func() {
		local, localWarnings = collectors.local(ctx)
	})
	// Use the caller for one probe while the other two run concurrently.
	auth, queue, apiErr := collectors.api(ctx)
	wg.Wait()

	s := NowSnapshot{
		GeneratedAt: generatedAt,
		Web:         web,
		Local:       local,
		Queue:       queue,
		Auth:        auth,
		Warnings:    append([]string(nil), localWarnings...),
		Meta: map[string]string{
			"config_path": configPath,
		},
	}
	if s.Auth.Source == authn.SourceEnvironment && s.Queue.Status == QueueUnauthorized {
		s.Warnings = append(s.Warnings, RejectedEnvironmentHint)
	}
	commands := s.SuggestedCommands()
	s.Actions = make([]string, len(commands))
	for i, args := range commands {
		s.Actions[i] = NowActionPrefix + strings.Join(args, " ")
	}
	return s, apiErr
}

func (r Runtime) collectWebPlaybackSnapshot(ctx context.Context, cfg config.Config) NowWebPlaybackSnapshot {
	lookPath := r.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	if _, err := lookPath("osascript"); err != nil {
		return NowWebPlaybackSnapshot{State: browsercontrol.PlaybackStateUnknown, Error: "osascript not found"}
	}
	newWebController := r.NewWebController
	if newWebController == nil {
		newWebController = browsercontrol.New
	}
	controller, err := newWebController(browsercontrol.Options{
		Browser:     cfg.Browser,
		BrowserApp:  cfg.BrowserApp,
		URLContains: cfg.URLContains,
	})
	if err != nil {
		return NowWebPlaybackSnapshot{State: browsercontrol.PlaybackStateUnknown, Error: err.Error()}
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	st, err := controller.Status(ctx)
	if err != nil {
		return NowWebPlaybackSnapshot{State: browsercontrol.PlaybackStateUnknown, Error: err.Error()}
	}
	return NowWebPlaybackSnapshot{
		State:           st.State,
		PlaybackDetails: st.PlaybackDetails,
	}
}

func collectLocalStatus(ctx context.Context) (NowLocalStatus, []string) {
	controller, err := localplayback.New(localplayback.Options{
		StatePath: config.StatePath(),
		UserAgent: "pocketcastsctl",
	})
	if err != nil {
		return NowLocalStatus{Status: LocalError, Error: err.Error()}, nil
	}
	localCtx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	snapshot, err := controller.Snapshot(localCtx)
	if err != nil {
		return NowLocalStatus{Status: LocalError, Error: err.Error()}, snapshot.Warnings
	}
	return localStatusFromSnapshot(snapshot), snapshot.Warnings
}

func localStatusFromSnapshot(snapshot localplayback.Snapshot) NowLocalStatus {
	switch snapshot.Status {
	case localplayback.StatusPlaying:
		return NowLocalStatus{Status: LocalPlaying, Title: strings.TrimSpace(snapshot.Title)}
	case localplayback.StatusPaused:
		return NowLocalStatus{Status: LocalPaused, Title: strings.TrimSpace(snapshot.Title)}
	case localplayback.StatusStopped:
		return NowLocalStatus{Status: LocalStopped}
	default:
		return NowLocalStatus{Status: LocalError, Error: "unknown local playback state"}
	}
}

func (result upNextProbeResult) nowStatus(opts NowOptions) (NowAuthStatus, NowQueueStatus) {
	return result.authStatus(opts.VerifyAuth), result.queueStatus()
}

func probeNowAPI(ctx context.Context, cfg config.Config, opts NowOptions, managerOpts authn.ManagerOptions) upNextProbeResult {
	policy := upnextretry.Dashboard()
	if opts.VerifyAuth {
		ctx = upnextcache.Live(ctx)
		policy = upnextretry.VerifiedDashboard()
	}
	return newAuthCheck(cfg, managerOpts).probe(ctx, policy)
}

// SuggestedCommands returns arguments for the interactive picker. The strings
// in the JSON report are for display only and never parsed for execution.
func (s NowSnapshot) SuggestedCommands() [][]string {
	// At most two authentication, one web, one local and one queue action.
	actions := make([][]string, 0, 5)
	add := func(args ...string) { actions = append(actions, args) }

	switch {
	case s.Auth.Status == AuthUnavailable:
		add("auth", "status")
	case s.Auth.Status == AuthMissing, s.Auth.Status == AuthUnauthorized, s.Queue.Status == QueueUnauthorized:
		if s.Auth.Source == authn.SourceEnvironment {
			add("auth", "status")
			add("auth", "verify")
		} else {
			add("auth", "login")
			add("auth", "import-browser", "--browser", "dia")
		}
	}
	switch s.Web.State {
	case browsercontrol.PlaybackStatePaused:
		add("web", "toggle")
	case browsercontrol.PlaybackStatePlaying:
		add("web", "next")
	}
	switch s.Local.Status {
	case LocalPaused:
		add("local", "resume")
	case LocalStopped:
		if s.Queue.Status == QueueReady && s.Queue.InProgressCount > 0 {
			add("local", "pick", "--in-progress", "--recent")
		}
	}
	if s.Queue.Status == QueueReady {
		add("queue", "api", "pick", "--recent")
	}
	if s.Queue.Status == QueueEmpty || len(actions) == 0 {
		add("queue", "api", "ls")
	}
	return actions
}
