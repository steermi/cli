package launch

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/steermi/agent-contracts/activity"

	"github.com/steermi/agent-contracts/locallaunch"
	"github.com/steermi/cli/internal/agent"
	"github.com/steermi/cli/internal/api"
	"github.com/steermi/cli/internal/config"
	"github.com/steermi/cli/internal/gitx"
	"github.com/steermi/cli/internal/profile"
	"github.com/steermi/cli/internal/ui"
	"github.com/steermi/cli/plugin"
)

// RunOptions control `steermi run`.
type RunOptions struct {
	PublicID string
	// Here prepares the current checkout instead of a new worktree.
	Here bool
	// NoAgent only prepares the checkout (branch + TASK.md).
	NoAgent    bool
	Background bool
	// PauseAfterStep asks the flow to wait for a person after each step
	// (step mode ask) instead of continuing by itself.
	PauseAfterStep bool
	// Agent picks the agent, profile and model (see AgentFlags).
	Agent AgentFlags
	Cwd   string
	// In answers the launch card; prompts appear only when In and Out are
	// terminals.
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

type workItem struct {
	ID            string   `json:"id"`
	Identifier    string   `json:"identifier"`
	Title         string   `json:"title"`
	Type          string   `json:"type"`
	ProjectID     string   `json:"project_id"`
	RepositoryIDs []string `json:"repository_ids"`
}

var errNoRepository = errors.New("this step changes code, but the project has no connected repository; connect one in Steermi (project settings, Repositories) and start the step again")

// claimed is a launch this device holds: its brief, and the repository and
// revision it works on.
type claimed struct {
	bundle *api.Bundle
	wi     workItem
	repo   api.Repository
	// repoDir is the local clone, or the developer's directory when the step
	// needs no repository.
	repoDir string
	// pin is the commit the run was given for repo.
	pin string
}

func (c claimed) auth() api.Auth { return api.TokenAuth(c.bundle.LaunchToken) }

// checkout is where the agent works.
type checkout struct{ dir, branch, base string }

// Run claims a launch, prepares the checkout and starts the agent.
func Run(ctx context.Context, o RunOptions) error {
	if !locallaunch.IsPublicID(o.PublicID) {
		return fmt.Errorf("%q is not a launch id (expected lx_ followed by 10 letters or digits)", o.PublicID)
	}
	client, err := api.Load()
	if err != nil {
		return err
	}
	c, err := claim(ctx, client, o)
	if err != nil {
		return err
	}
	if err := c.pinRevision(ctx, client, o); err != nil {
		return err
	}
	at, err := c.prepare(o)
	if err != nil {
		return err
	}
	state, err := c.save(at)
	if err != nil {
		return err
	}
	if err := writeCheckoutFiles(at.dir, c.bundle, c.wi); err != nil {
		return err
	}
	if o.NoAgent {
		fmt.Fprintf(o.Out, "\n%s · %s\n  checkout  %s\n  branch    %s (from %s)\n\n", c.wi.Identifier, c.wi.Title, at.dir, orDash(at.branch), at.base)
		fmt.Fprintf(o.Out, "Checkout ready. Brief: %s\nWhen finished: steermi done\n", filepath.Join(at.dir, MarkerDir, "TASK.md"))
		return nil
	}
	return c.start(ctx, client, state, at, o)
}

// claim takes the launch for this device and finds the local clone it works
// in.
func claim(ctx context.Context, client *api.Client, o RunOptions) (*claimed, error) {
	fmt.Fprintf(o.Out, "Claiming %s…\n", o.PublicID)
	bundle, err := client.Claim(ctx, o.PublicID, o.stepMode())
	if err != nil {
		return nil, friendlyClaimError(err)
	}
	c := &claimed{bundle: bundle}
	_ = json.Unmarshal([]byte(bundle.WorkItemJSON), &c.wi)
	if c.wi.Identifier == "" {
		c.wi.Identifier = o.PublicID
	}
	if c.wi.ProjectID == "" {
		c.wi.ProjectID = bundle.Launch.ProjectID
	}

	repos, listErr := client.Repositories(ctx, c.wi.ProjectID, c.auth())
	if listErr != nil {
		fmt.Fprintf(o.Err, "warning: could not list the project's repositories: %v\n", listErr)
	}
	c.repo, c.repoDir, err = resolveRepo(o.Cwd, repos, c.wi.RepositoryIDs)
	if err == nil {
		return c, nil
	}
	// Another directory or `steermi repos link` fixes this, and the run
	// waits for it; pinRevision ends a run whose project has no repositories.
	if bundle.Launch.Runner.ChangesCode() && (listErr != nil || len(repos) > 0) {
		return nil, err
	}
	// Planning and document reviews need no repository. Keep task files in the
	// developer's chosen directory without changing git configuration.
	c.repo, c.repoDir = api.Repository{}, o.Cwd
	if c.repoDir == "" {
		if c.repoDir, err = os.Getwd(); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// pinRevision checks that the launch still belongs to its activity run and
// reads the commit the run was given for the repository.
func (c *claimed) pinRevision(ctx context.Context, client *api.Client, o RunOptions) error {
	launch := c.bundle.Launch
	if launch.ActivityRunID == "" || launch.InputDigest == "" || launch.ActivityGeneration < 1 {
		return errors.New("launch has no canonical activity binding")
	}
	var bound runView
	if err := client.Do(ctx, http.MethodGet, "/ai/activities/"+launch.ActivityRunID, nil, &bound, c.auth()); err != nil {
		return err
	}
	if bound.ID != launch.ActivityRunID || bound.InputDigest != launch.InputDigest || bound.Generation != launch.ActivityGeneration {
		return errors.New("activity binding changed; resume from Steermi")
	}
	// What the flow does after this step, before anything is prepared or
	// the agent starts (the device cannot read the run before the claim,
	// which records --pause-after-step on it).
	if line := consentLine(c.bundle.Loop, bound.StepMode); line != "" {
		fmt.Fprintln(o.Out, line)
	}
	if line := o.stepModeRefused(bound.StepMode); line != "" {
		fmt.Fprintln(o.Out, line)
	}
	pinned := false
	for _, ref := range bound.Inputs {
		pinned = pinned || ref.Kind == "repository"
		if ref.Kind == "repository" && ref.RepositoryID == c.repo.ID {
			if c.pin != "" && c.pin != ref.CommitSHA {
				return errors.New("ambiguous repository input revisions")
			}
			c.pin = ref.CommitSHA
		}
	}
	if !launch.Runner.ChangesCode() {
		return nil
	}
	if !pinned {
		// The claim made the run active, and no retry can give it a
		// repository: end it, or the work item shows it running for good.
		if err := client.Do(ctx, http.MethodPost, "/ai/local-launches/"+url.PathEscape(launch.ID)+"/finish",
			map[string]any{"state": "failed", "summary": "The project has no connected repository."}, nil, c.auth()); err != nil {
			fmt.Fprintf(o.Err, "warning: could not end the run in Steermi: %v\n", err)
		}
		return errNoRepository
	}
	if c.repo.ID == "" || c.pin == "" {
		return errors.New("a code run needs a pinned repository revision")
	}
	return nil
}

// prepare puts the launch's branch in the current checkout (--here) or in a
// worktree of its own.
func (c *claimed) prepare(o RunOptions) (checkout, error) {
	launch := c.bundle.Launch
	at := checkout{dir: c.repoDir, branch: launch.Branch, base: launch.BaseBranch}
	if at.base == "" {
		at.base = gitx.DefaultBranch(c.repoDir)
	}
	switch {
	case at.branch == "":
	case o.Here:
		if err := gitx.CheckoutPinnedBranch(c.repoDir, at.branch, c.pin); err != nil {
			return checkout{}, fmt.Errorf("switch to %s: %w", at.branch, err)
		}
	default:
		dir, err := worktreePath(c.repoDir, c.repo, c.wi.Identifier)
		if err != nil {
			return checkout{}, err
		}
		if existing, e := gitx.CurrentBranch(dir); e == nil && existing != at.branch {
			dir += "-" + safeName(launch.ActivityRunID)[:8]
		}
		at.dir = dir
		fmt.Fprintf(o.Out, "Preparing worktree %s on %s…\n", at.dir, at.branch)
		if err := gitx.EnsureWorktree(c.repoDir, at.dir, at.branch, c.pin); err != nil {
			return checkout{}, err
		}
	}
	if c.repo.ID != "" {
		if err := gitx.ExcludeSteermi(at.dir); err != nil {
			return checkout{}, err
		}
	}
	return at, nil
}

// save records the launch on this device. Running it again keeps the mirror
// position and the agent run, so nothing is mirrored twice and the agent
// continues where it was.
func (c *claimed) save(at checkout) (*config.LaunchState, error) {
	launch := c.bundle.Launch
	state := config.LaunchState{
		ActivityRunID: launch.ActivityRunID, InputDigest: launch.InputDigest, ActivityGeneration: launch.ActivityGeneration,
		LaunchID: launch.ID, PublicID: launch.PublicID, SessionID: launch.SessionID,
		WorkItemID: launch.WorkItemID, Identifier: c.wi.Identifier, Runner: launch.Runner, SkillName: c.bundle.SkillName,
		Branch: at.branch, BaseBranch: at.base, Worktree: at.dir, RepositoryID: c.repo.ID,
		RepoKey: gitx.NormalizeRemote(c.repo.CloneURL), LaunchToken: c.bundle.LaunchToken,
		ClaudeSessionID: c.bundle.ClaudeSessionID,
	}
	if t, err := time.Parse(time.RFC3339, c.bundle.TokenExpiresAt); err == nil {
		state.TokenExpiry = t
	}
	return config.UpdateLaunch(state.LaunchID, func(s *config.LaunchState) {
		state.MirrorOffset, state.AgentRun = s.MirrorOffset, s.AgentRun
		*s = state
	})
}

// start resolves the agent, asks to confirm it on a terminal, and runs it.
func (c *claimed) start(ctx context.Context, client *api.Client, state *config.LaunchState, at checkout, o RunOptions) error {
	runner, hint := c.bundle.Launch.Runner, c.bundle.ModelHint
	profiles, err := profile.Load()
	if err != nil {
		return err
	}
	sel, err := resolveAgent(profiles, o.Agent, runner, at.dir, hint)
	if err != nil {
		return err
	}
	mode := agent.Interactive
	if o.Background || c.bundle.Launch.Mode == "background" {
		mode = agent.Background
	}
	allowed := loadAllowedTools(at.dir)
	redraw := func(s selection) {
		launchCard(o.Out, state, c.wi.Title, at.dir, at.branch, at.base, s, len(allowed))
	}
	redraw(sel)
	if mode == agent.Interactive && !o.Agent.Yes && profiles.Follow() != profile.FollowAuto && ui.IsTerminal(o.In) && ui.IsTerminal(o.Out) {
		sel, err = confirmCard(o.In, o.Out, profiles, o.Agent, runner, at.dir, hint, sel, redraw)
		if errors.Is(err, ui.ErrCancelled) {
			fmt.Fprintf(o.Out, "\nCheckout ready, agent not started. Start it later with `steermi run %s`.\n", state.PublicID)
			return nil
		}
		if err != nil {
			return err
		}
	}
	bin, err := agent.Binary(sel.adapter)
	if err != nil {
		return err
	}
	run, resume := nextAgentRun(state, sel, timeNow())
	l := agent.Launch{
		Mode: mode, Identifier: c.wi.Identifier, Title: c.wi.Title, SystemPrompt: c.bundle.SystemPrompt,
		SessionID: run.SessionID, Resume: resume, Runner: runner, AllowedTools: allowed,
		Model: sel.Model, Effort: sel.Effort, Dir: at.dir, SteermiBin: steermiBin(),
	}
	if sel.adapter.Caps().Plugin {
		if l.PluginDir, err = pluginDirFor(); err != nil {
			return err
		}
	}
	cmd, err := sel.adapter.Command(l)
	if err != nil {
		return err
	}
	state, err = config.UpdateLaunch(state.LaunchID, func(s *config.LaunchState) {
		if !resume {
			s.MirrorOffset = 0 // a new transcript
		}
		s.AgentRun = run
	})
	if err != nil {
		return err
	}
	return runAgent(ctx, client, state, sel.adapter, bin, cmd, at.dir, mode, o)
}

// stepMode is the step mode the claim asks for: ask with
// --pause-after-step, else the run's own.
func (o RunOptions) stepMode() activity.StepMode {
	if o.PauseAfterStep {
		return activity.StepModeAsk
	}
	return ""
}

// stepModeRefused words a --pause-after-step the claim could not record:
// Steermi applies it only while the run's flow can still continue (its
// guard decides), so the run read after the claim may keep its own mode.
func (o RunOptions) stepModeRefused(got activity.StepMode) string {
	want := o.stepMode()
	if want == "" || got.OrDefault() == want.OrDefault() {
		return ""
	}
	return "Note: --pause-after-step was not applied (Steermi records it only on a run whose flow can still continue); this run keeps its step mode."
}

func friendlyClaimError(err error) error {
	switch {
	case api.IsCode(err, "LOCAL_LAUNCH_NOT_FOUND"):
		return errors.New("launch not found — it may belong to someone else, or the id is mistyped")
	case api.IsCode(err, "LOCAL_LAUNCH_EXPIRED"):
		return errors.New("launch expired — start a new one from Steermi (Work locally) or with `steermi work <KEY>`")
	case api.IsCode(err, "LOCAL_LAUNCH_ALREADY_CLAIMED"):
		return errors.New("this launch is already running on another device")
	case api.IsCode(err, "LOCAL_LAUNCH_DISABLED"):
		return errors.New("local launch is not enabled on this Steermi installation")
	}
	return err
}

// resolveRepo picks the local checkout: the current directory when its remote
// is one of the project's repositories, otherwise a linked checkout.
func resolveRepo(cwd string, repos []api.Repository, preferred []string) (api.Repository, string, error) {
	if len(preferred) > 0 {
		order := map[string]int{}
		for i, id := range preferred {
			order[id] = i + 1
		}
		sortRepos(repos, order)
	}
	links, _ := config.LoadRepoLinks()
	if top, err := gitx.Toplevel(cwd); err == nil {
		if remote, err := gitx.RemoteURL(top, "origin"); err == nil {
			norm := gitx.NormalizeRemote(remote)
			for _, r := range repos {
				if gitx.NormalizeRemote(r.CloneURL) == norm {
					return r, top, nil
				}
			}
			if len(repos) == 0 {
				return api.Repository{CloneURL: remote}, top, nil
			}
		}
	}
	for _, r := range repos {
		if dir := links[gitx.NormalizeRemote(r.CloneURL)]; dir != "" {
			if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
				return r, dir, nil
			}
		}
	}
	if len(repos) == 0 {
		return api.Repository{}, "", errors.New("this project has no connected repository and the current directory is not a git checkout — cd into your checkout and run again")
	}
	names := make([]string, 0, len(repos))
	for _, r := range repos {
		names = append(names, gitx.NormalizeRemote(r.CloneURL))
	}
	return api.Repository{}, "", fmt.Errorf("no local checkout linked for %s — run `steermi repos link` inside your checkout, or cd into it and run again", strings.Join(names, ", "))
}

func sortRepos(repos []api.Repository, order map[string]int) {
	rank := func(r api.Repository) int {
		if o := order[r.ID]; o > 0 {
			return o
		}
		return len(order) + 1
	}
	slices.SortStableFunc(repos, func(a, b api.Repository) int { return cmp.Compare(rank(a), rank(b)) })
}

// WorktreeRoot is ~/.steermi/worktrees; tests override it.
var WorktreeRoot = func() (string, error) {
	if d := os.Getenv("STEERMI_WORKTREES"); d != "" {
		return d, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".steermi", "worktrees"), nil
}

func worktreePath(repoDir string, repo api.Repository, identifier string) (string, error) {
	root, err := WorktreeRoot()
	if err != nil {
		return "", err
	}
	slug := filepath.Base(repoDir)
	if norm := gitx.NormalizeRemote(repo.CloneURL); norm != "" {
		slug = filepath.Base(norm)
	}
	return filepath.Join(root, safeName(slug), safeName(identifier)), nil
}

func safeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-.")
	if out == "" {
		return "task"
	}
	return out
}

func writeCheckoutFiles(dir string, b *api.Bundle, wi workItem) error {
	md := filepath.Join(dir, MarkerDir)
	if err := os.MkdirAll(md, 0o755); err != nil {
		return err
	}
	marker, _ := json.MarshalIndent(Marker{
		LaunchID: b.Launch.ID, PublicID: b.Launch.PublicID, SessionID: b.Launch.SessionID,
		WorkItemID: b.Launch.WorkItemID, Identifier: wi.Identifier, ProjectID: wi.ProjectID,
	}, "", "  ")
	for name, content := range map[string][]byte{
		"launch.json": marker,
		"TASK.md":     []byte(b.TaskMarkdown),
		"SYSTEM.md":   []byte(b.SystemPrompt),
	} {
		if err := os.WriteFile(filepath.Join(md, name), content, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func pluginDirFor() (string, error) {
	if agent.PluginInstalled() {
		return "", nil
	}
	cfg, err := config.Dir()
	if err != nil {
		return "", err
	}
	exe, err := os.Executable()
	if err != nil {
		exe = "steermi"
	}
	return plugin.Write(filepath.Join(cfg, "plugin"), exe)
}

func runAgent(ctx context.Context, client *api.Client, state *config.LaunchState, a agent.Agent, bin string, ac agent.Command, dir string, mode agent.Mode, o RunOptions) error {
	cmd := exec.CommandContext(ctx, bin, ac.Args...)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "STEERMI_LAUNCH_ID="+state.LaunchID), ac.Env...)
	if mode == agent.Interactive {
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		// The agent owns Ctrl+C while it runs; the CLI just waits.
		signal.Ignore(syscall.SIGINT)
		defer signal.Reset(syscall.SIGINT)
	} else {
		logFile, err := os.OpenFile(filepath.Join(dir, MarkerDir, "agent.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		defer func() { _ = logFile.Close() }()
		cmd.Stdout, cmd.Stderr = logFile, logFile
		fmt.Fprintf(o.Out, "\nRunning %s in the background (log: %s). Follow along in Steermi.\n", agent.Title(a), logFile.Name())
	}
	if mode == agent.Interactive {
		fmt.Fprintf(o.Out, "\nStarting %s…\n\n", agent.Title(a))
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", a.Bin(), err)
	}
	stop := make(chan struct{})
	go heartbeat(ctx, client, state, cmd, mode, !a.Caps().Plugin, stop)
	err := cmd.Wait()
	close(stop)

	ensureSession(state)
	active := activeFromDisk(state, client)
	active.Root = dir
	if ferr := Flush(context.Background(), active, ""); ferr != nil {
		fmt.Fprintf(o.Err, "warning: final transcript sync failed: %v\n", ferr)
	}
	fmt.Fprintf(o.Out, "\n%s exited. Next: `steermi done` to finish, `steermi handoff` to continue in Steermi, or `steermi run %s` to resume.\n", agent.Title(a), state.PublicID)
	if err != nil && mode == agent.Background {
		return fmt.Errorf("%s: %w", a.Bin(), err)
	}
	return nil
}

// heartbeat keeps the launch token (and the session lock) fresh while the
// agent runs, mirrors background runs and agents without hooks, and stops a background run the
// developer cancelled in Steermi.
func heartbeat(ctx context.Context, client *api.Client, state *config.LaunchState, cmd *exec.Cmd, mode agent.Mode, mirrorHere bool, stop <-chan struct{}) {
	refresh := time.NewTicker(5 * time.Minute)
	defer refresh.Stop()
	poll := time.NewTicker(15 * time.Second)
	defer poll.Stop()
	for {
		select {
		case <-stop:
			return
		case <-refresh.C:
			if token, exp, err := client.RefreshLaunchToken(ctx, state.LaunchID); err == nil {
				_, _ = config.UpdateLaunch(state.LaunchID, func(s *config.LaunchState) {
					s.LaunchToken = token
					if t, perr := time.Parse(time.RFC3339, exp); perr == nil {
						s.TokenExpiry = t
					}
				})
			} else if api.IsCode(err, "LOCAL_LAUNCH_NOT_RUNNING") && mode == agent.Background && cmd.Process != nil {
				_ = cmd.Process.Signal(syscall.SIGTERM)
			}
		case <-poll.C:
			// Agents without hooks are mirrored from here while they run.
			if mode == agent.Background || mirrorHere {
				ensureSession(state)
				_ = Flush(ctx, activeFromDisk(state, client), "")
			}
			if mode != agent.Background {
				continue
			}
			if l, err := client.GetLaunch(ctx, state.LaunchID); err == nil && l.State == "cancelled" && cmd.Process != nil {
				_ = cmd.Process.Signal(syscall.SIGTERM)
			}
		}
	}
}

// activeFromDisk builds an Active from the stored launch state, which other
// processes (hooks) and the heartbeat update, falling back to fallback.
func activeFromDisk(fallback *config.LaunchState, client *api.Client) *Active {
	state := fallback
	if cur, err := config.LoadLaunch(fallback.LaunchID); err == nil {
		state = cur
	}
	return &Active{State: state, Client: client, Now: time.Now}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
