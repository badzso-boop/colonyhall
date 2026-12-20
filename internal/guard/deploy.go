// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"colonyhall/internal/apispec"
)

const (
	deployQueuePoll    = time.Minute
	deployQueueOff     = 10 * time.Minute
	deployExecTimeout  = 30 * time.Minute
	maxDeployLogBytes  = 256 * 1024
	defaultComposeProj = "colony-deploy"
)

func (s *Supervisor) wakeDeploys() {
	if s.deployWake == nil {
		return
	}
	select {
	case s.deployWake <- struct{}{}:
	default:
	}
}

func (s *Supervisor) runQueuedDeploys(ctx context.Context) {
	wait := 20 * time.Second
	for {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-s.deployWake:
			timer.Stop()
		}
		wait = s.drainDeployQueue(ctx)
	}
}

func (s *Supervisor) drainDeployQueue(ctx context.Context) time.Duration {
	s.mu.Lock()
	ready := s.projectsScanned || len(s.projectLocs) > 0
	s.mu.Unlock()
	if !ready {
		return 10 * time.Second
	}
	deploys, err := s.host.QueuedDeploys(ctx)
	var ae *APIError
	if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
		return deployQueueOff
	}
	if err != nil {
		if ctx.Err() == nil {
			s.Log.Warn("guard: deploy queue", "err", err)
		}
		return deployQueuePoll
	}
	for _, d := range deploys {
		if ctx.Err() != nil {
			break
		}
		if d.State == apispec.DeployStateStopped {
			s.stopDeployedStack(ctx, d)
			continue
		}
		if d.State == apispec.DeployStateQueued {
			s.executeDeploy(ctx, d)
		}
	}
	return deployQueuePoll
}

func (s *Supervisor) checkoutOfProject(projectID string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.projectLocs {
		if l.ProjectID == projectID {
			return l.Path
		}
	}
	return ""
}

func (s *Supervisor) deployEnvPath() string {
	if p := strings.TrimSpace(s.Cfg.Projects.DeployEnvFile); p != "" {
		return p
	}
	if s.Cfg.HostTokenFile != "" {
		return filepath.Join(filepath.Dir(s.Cfg.HostTokenFile), "deploy.env")
	}
	return ""
}

func (s *Supervisor) executeDeploy(ctx context.Context, d apispec.DeployRequest) {
	deployID := d.Id.String()
	claimed, err := s.host.ClaimDeploy(ctx, deployID)
	var ae *APIError
	if errors.As(err, &ae) && (ae.Status == http.StatusConflict || ae.Status == http.StatusNotFound) {
		return
	}
	if err != nil {
		s.Log.Warn("guard: claim deploy", "deploy", deployID, "err", err)
		return
	}
	d = claimed

	var entries []apispec.HostDeployLogEntry
	logLine := func(stream apispec.DeployLogStream, line string) {
		entries = append(entries, apispec.HostDeployLogEntry{Stream: &stream, Line: line})
	}
	failDeploy := func(status apispec.HostFinishDeployStatus, code *int, msg string) {
		cleanMsg := Redact(msg)
		if cleanMsg != "" {
			logLine(apispec.DeployLogStreamSystem, cleanMsg)
		}
		_ = s.host.AppendDeployLogs(ctx, deployID, entries)
		_, _ = s.host.FinishDeploy(context.WithoutCancel(ctx), deployID, apispec.HostFinishDeployRequest{
			Status:       status,
			ExitCode:     code,
			ErrorMessage: &cleanMsg,
		})
	}

	dir := s.checkoutOfProject(d.ProjectId.String())
	if dir == "" {
		failDeploy(apispec.HostFinishDeployStatusError, nil, "no checkout of the project on this machine")
		return
	}

	runCtx, cancel := context.WithTimeout(ctx, deployExecTimeout)
	defer cancel()
	workDir, cleanup, err := checkoutAt(runCtx, dir, d.GitRef, d.CommitSha, filepath.Join(s.stateDir(), "deploy-worktrees", deployID))
	if err != nil {
		failDeploy(apispec.HostFinishDeployStatusError, nil, "checkout failed: "+err.Error())
		return
	}
	defer cleanup()

	resolvedSHA, _ := gitIn(runCtx, workDir, "rev-parse", "HEAD")

	relPath, err := cleanCommandPath(workDir, d.CommandPath)
	if err != nil {
		failDeploy(apispec.HostFinishDeployStatusError, nil, "invalid command path: "+err.Error())
		return
	}

	secretEnv, secretVals, err := loadDeploySecrets(s.deployEnvPath(), d.SecretNames)
	if err != nil {
		failDeploy(apispec.HostFinishDeployStatusError, nil, err.Error())
		return
	}

	scrub := func(text string) string {
		return RedactSecrets(text, secretVals)
	}

	logLine(apispec.DeployLogStreamSystem, fmt.Sprintf("deploying %s (%s) at %s", d.EnvironmentName, d.Kind, resolvedSHA))

	env := append(os.Environ(),
		"COLONY_DEPLOY_ID="+deployID,
		"COLONY_DEPLOY_ENV="+d.EnvironmentName,
		"COLONY_DEPLOY_REF="+d.GitRef,
		"COLONY_DEPLOY_COMMIT="+resolvedSHA,
		"COLONY_DEPLOY_URL="+d.Url,
	)
	env = append(env, secretEnv...)

	var exitCode int
	switch string(d.Kind) {
	case "script":
		if runtime.GOOS == "windows" {
			lower := strings.ToLower(relPath)
			switch {
			case strings.HasSuffix(lower, ".cmd") || strings.HasSuffix(lower, ".bat"):
				exitCode, err = s.runDeployCommand(runCtx, workDir, env, scrub, logLine, "cmd.exe", "/C", filepath.FromSlash(relPath))
			default:
				if sh := findPOSIXShell(); sh != "" {
					exitCode, err = s.runDeployCommand(runCtx, workDir, env, scrub, logLine, sh, relPath)
				} else {
					exitCode, err = s.runDeployCommand(runCtx, workDir, env, scrub, logLine, "cmd.exe", "/C", filepath.FromSlash(relPath))
				}
			}
		} else {
			exitCode, err = s.runDeployCommand(runCtx, workDir, env, scrub, logLine, "sh", relPath)
		}
	case "compose-remote", "preview":
		proj := composeDeployProject(d.ProjectId.String(), d.EnvironmentName)
		exitCode, err = s.runDeployCommand(runCtx, workDir, env, scrub, logLine, "docker", "compose", "-f", relPath, "-p", proj, "up", "-d", "--wait")
	case "static":
		exitCode, err = s.deployStaticDir(workDir, relPath, d.EnvironmentName, logLine)
		if err != nil {
			exitCode = 1
		}
	default:
		failDeploy(apispec.HostFinishDeployStatusError, nil, "unsupported environment kind "+string(d.Kind))
		return
	}

	if err != nil {
		code := exitCode
		errText := scrub(err.Error())
		failDeploy(apispec.HostFinishDeployStatusFailed, &code, errText)
		return
	}

	_ = s.host.AppendDeployLogs(ctx, deployID, entries)
	zero := 0
	_, _ = s.host.FinishDeploy(context.WithoutCancel(ctx), deployID, apispec.HostFinishDeployRequest{
		Status:    apispec.HostFinishDeployStatusSucceeded,
		ExitCode:  &zero,
		CommitSha: &resolvedSHA,
	})
}

func (s *Supervisor) stopDeployedStack(ctx context.Context, d apispec.DeployRequest) {
	deployID := d.Id.String()
	dir := s.checkoutOfProject(d.ProjectId.String())
	if dir != "" && (d.Kind == apispec.DeployKindComposeRemote || d.Kind == apispec.DeployKindPreview) {
		runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		workDir, cleanup, err := checkoutAt(runCtx, dir, d.GitRef, d.CommitSha, filepath.Join(s.stateDir(), "deploy-stop", deployID))
		if err == nil {
			if relPath, perr := cleanCommandPath(workDir, d.CommandPath); perr == nil {
				proj := composeDeployProject(d.ProjectId.String(), d.EnvironmentName)
				args := []string{"compose", "-f", relPath, "-p", proj, "down", "--remove-orphans"}
				if s.Run != nil {
					_, _, _ = s.Run(runCtx, workDir, "docker", args, os.Environ())
				} else {
					cmd := exec.CommandContext(runCtx, "docker", args...) // #nosec G204 -- fixed compose args
					cmd.Dir = workDir
					_ = cmd.Run()
				}
			}
			cleanup()
		}
		cancel()
	}
	zero := 0
	_, _ = s.host.FinishDeploy(context.WithoutCancel(ctx), deployID, apispec.HostFinishDeployRequest{
		Status:   apispec.HostFinishDeployStatusStopped,
		ExitCode: &zero,
	})
}

func (s *Supervisor) runDeployCommand(
	ctx context.Context,
	dir string,
	env []string,
	scrub func(string) string,
	logLine func(apispec.DeployLogStream, string),
	bin string,
	args ...string,
) (int, error) {
	if s.Run != nil {
		outB, errB, rerr := s.Run(ctx, dir, bin, args, env)
		appendLines(string(outB), apispec.DeployLogStreamStdout, scrub, logLine)
		appendLines(string(errB), apispec.DeployLogStreamStderr, scrub, logLine)
		if rerr != nil {
			var ee *exec.ExitError
			if errors.As(rerr, &ee) {
				return ee.ExitCode(), rerr
			}
			return 1, rerr
		}
		return 0, nil
	}
	var outBuf, errBuf bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, args...) // #nosec G204 -- fixed command in repo worktree
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdout = &limitBytesWriter{buf: &outBuf, max: maxDeployLogBytes}
	cmd.Stderr = &limitBytesWriter{buf: &errBuf, max: maxDeployLogBytes}
	err := cmd.Run()
	appendLines(outBuf.String(), apispec.DeployLogStreamStdout, scrub, logLine)
	appendLines(errBuf.String(), apispec.DeployLogStreamStderr, scrub, logLine)
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode(), err
		}
		return 1, err
	}
	return 0, nil
}

func (s *Supervisor) deployStaticDir(workDir, relPath, envName string, logLine func(apispec.DeployLogStream, string)) (int, error) {
	src := filepath.Join(workDir, relPath)
	info, err := os.Stat(src)
	if err != nil {
		return 1, err
	}
	dst := filepath.Join(s.stateDir(), "static-deploys", envName)
	if err := os.RemoveAll(dst); err != nil {
		return 1, err
	}
	if err := os.MkdirAll(dst, 0o750); err != nil {
		return 1, err
	}
	copied := 0
	if !info.IsDir() {
		data, err := os.ReadFile(src) // #nosec G304 -- validated relative path inside repo worktree
		if err != nil {
			return 1, err
		}
		if err := os.WriteFile(filepath.Join(dst, filepath.Base(src)), data, 0o640); err != nil {
			return 1, err
		}
		copied = 1
	} else {
		err := filepath.WalkDir(src, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, err := filepath.Rel(src, path)
			if err != nil {
				return err
			}
			target := filepath.Join(dst, rel)
			if d.IsDir() {
				return os.MkdirAll(target, 0o750)
			}
			if d.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("symlinks are not allowed in static deploy output: %s", rel)
			}
			data, err := os.ReadFile(path) // #nosec G304 -- validated static deploy tree
			if err != nil {
				return err
			}
			copied++
			return os.WriteFile(target, data, 0o640)
		})
		if err != nil {
			return 1, err
		}
	}
	logLine(apispec.DeployLogStreamStdout, fmt.Sprintf("synced %d static file(s) from %s to %s", copied, relPath, dst))
	return 0, nil
}

type limitBytesWriter struct {
	buf *bytes.Buffer
	max int
}

func (w *limitBytesWriter) Write(p []byte) (int, error) {
	if w.buf.Len() < w.max {
		rem := w.max - w.buf.Len()
		if len(p) > rem {
			_, _ = w.buf.Write(p[:rem])
		} else {
			_, _ = w.buf.Write(p)
		}
	}
	return len(p), nil
}

func appendLines(raw string, stream apispec.DeployLogStream, scrub func(string) string, out func(apispec.DeployLogStream, string)) {
	sc := bufio.NewScanner(strings.NewReader(raw))
	for sc.Scan() {
		out(stream, scrub(sc.Text()))
	}
}

func composeDeployProject(projectID, envName string) string {
	short := projectID
	if len(short) > 8 {
		short = short[:8]
	}
	return fmt.Sprintf("%s-%s-%s", defaultComposeProj, short, strings.ToLower(envName))
}

func cleanCommandPath(root, rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		return "", errors.New("environment ref (script or compose file path) is empty")
	}
	if filepath.IsAbs(rel) {
		return "", errors.New("path must be relative to the repository")
	}
	cleaned := filepath.Clean(rel)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", errors.New("path escapes repository")
	}
	full := filepath.Join(root, cleaned)
	rootReal, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	fullReal, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", err
	}
	if !within(fullReal, rootReal) {
		return "", errors.New("symlink escapes repository")
	}
	return cleaned, nil
}

// RedactSecrets masks exact secret values and standard credential patterns in deploy output.
func RedactSecrets(text string, secretValues []string) string {
	out := text
	for _, v := range secretValues {
		if len(v) >= 4 {
			out = strings.ReplaceAll(out, v, "[REDACTED]")
		}
	}
	return Redact(out)
}

func loadDeploySecrets(path string, names []string) ([]string, []string, error) {
	if len(names) == 0 {
		return nil, nil, nil
	}
	if path == "" {
		return nil, nil, errors.New("deploy secrets required by environment, but deploy_env_file is not configured")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, nil, fmt.Errorf("cannot open deploy secrets file: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, nil, errors.New("deploy secrets file must not be a symlink")
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return nil, nil, fmt.Errorf("deploy secrets file must have mode 0600 (got %04o)", info.Mode().Perm())
	}
	f, err := os.Open(path) // #nosec G304 -- host-configured secret file verified 0600 non-symlink
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = f.Close() }()

	available := map[string]string{}
	sc := bufio.NewScanner(io.LimitReader(f, 1<<20))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key := strings.TrimSpace(k)
		val := strings.TrimSpace(v)
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		available[key] = val
	}
	if err := sc.Err(); err != nil {
		return nil, nil, err
	}

	env := make([]string, 0, len(names))
	vals := make([]string, 0, len(names))
	for _, name := range names {
		val, ok := available[name]
		if !ok {
			return nil, nil, fmt.Errorf("missing secret %q in guard deploy secrets file", name)
		}
		env = append(env, name+"="+val)
		vals = append(vals, val)
	}
	return env, vals, nil
}
