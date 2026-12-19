package watch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/arocomputer/diffuse/src/cli/review"
	"github.com/arocomputer/diffuse/src/cli/service"
	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/runner"
	"github.com/arocomputer/diffuse/src/store/config"
	"github.com/arocomputer/diffuse/src/store/home"
)

// Run manages one local reviewer process per Diffuse home.
func Run(args []string, out, stderr io.Writer) int {
	if err := command(args, out); err != nil {
		fmt.Fprintln(stderr, "diffuse:", err)
		return 2
	}
	return 0
}

func command(args []string, out io.Writer) error {
	op := args[0]
	switch op {
	case "connect", "disconnect":
		if len(args) == 2 && args[1] == "github" && term.Interactive() {
			term.New(out).Prompt("Repository (owner/name)")
			var name string
			if _, err := fmt.Fscanln(term.Input, &name); err != nil {
				return err
			}
			args = append(args, name)
		}
		if len(args) != 3 || args[1] != "github" || !runner.ValidName(args[2]) {
			return fmt.Errorf("usage: diffuse %s github OWNER/REPO", op)
		}
	case "start":
		if len(args) > 2 || len(args) == 2 && args[1] != "--foreground" && args[1] != "--once" {
			return errors.New("usage: diffuse start [--foreground|--once]")
		}
		op = strings.Join(args, " ")
	default:
		if len(args) != 1 {
			return fmt.Errorf("usage: diffuse %s", op)
		}
	}
	base, err := home.Dir()
	if err != nil {
		return err
	}
	dir := filepath.Join(base, "watch")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	logs := filepath.Join(dir, "events.log")
	if op == "logs" {
		data, err := home.ReadFile(logs, 1<<20)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		_, err = out.Write(data)
		return err
	}
	if op == "start" || op == "stop" || op == "connect" || op == "disconnect" {
		control, err := os.Open(base)
		if err != nil {
			return err
		}
		defer control.Close()
		if err := syscall.Flock(int(control.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			return errors.New("another Diffuse setup or service change is in progress")
		}
	}
	if op == "stop" {
		if err := service.Stop(base); err != nil {
			return err
		}
	}
	lock, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer lock.Close()
	err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	busy := errors.Is(err, syscall.EWOULDBLOCK)
	if err != nil && !busy {
		return err
	}
	stop := filepath.Join(dir, "stop")
	if op == "stop" {
		if !busy {
			fmt.Fprintln(out, "  Stopped")
			return nil
		}
		if err := home.WriteFile(stop, nil); err != nil {
			return err
		}
		for range 100 {
			time.Sleep(50 * time.Millisecond)
			if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
				fmt.Fprintln(out, "  Stopped")
				return nil
			}
		}
		return errors.New("shutdown still pending, check diffuse status")
	}

	names, err := runner.Repositories(dir)
	if err != nil {
		return err
	}
	if op == "status" {
		return status(base, logs, names, busy, out)
	}
	if busy {
		return errors.New("Diffuse is running, use diffuse stop first")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if op == "connect" {
		return connect(ctx, dir, args[2], out)
	}
	if op == "disconnect" {
		if err := runner.Disconnect(dir, args[2]); err != nil {
			return err
		}
		fmt.Fprintln(out, "  Disconnected "+args[2]+". Revoke the machine approval separately.")
		return nil
	}
	if err := os.Remove(stop); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(names) == 0 {
		return errors.New("run diffuse setup first")
	}
	if op == "start" {
		return start(ctx, base, dir, lock, out)
	}
	return serve(ctx, cancel, dir, logs, out, op)
}

func preflight(ctx context.Context) error {
	settings, err := config.Current()
	if err != nil {
		return err
	}
	if settings.NeedsKey() {
		key, _, err := settings.Credential()
		if err != nil || key == "" {
			return errors.New("sign in with diffuse login or configure the provider for this process")
		}
	}
	return runner.CheckGitHub(ctx)
}

func serve(ctx context.Context, cancel context.CancelFunc, dir, logs string, out io.Writer, op string) error {
	stop := filepath.Join(dir, "stop")
	go func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if _, err := os.Stat(stop); err == nil {
					cancel()
					return
				}
			}
		}
	}()
	log := func(format string, values ...any) {
		line := time.Now().UTC().Format(time.RFC3339) + "  " + fmt.Sprintf(format, values...) + "\n"
		fmt.Fprint(out, line)
		data, _ := home.ReadFile(logs, 1<<20)
		if len(data) > 65536 {
			data = data[len(data)-32768:]
		}
		if err := home.WriteFile(logs, append(data, line...)); err != nil {
			fmt.Fprintln(out, "Cannot write events log")
		}
	}
	ready := filepath.Join(dir, "ready")
	if err := preflight(ctx); err != nil {
		if op == "start --foreground" {
			home.WriteFile(ready, []byte("failed"))
		}
		log("%v", err)
		return err
	}
	if op == "start --foreground" {
		if err := home.WriteFile(ready, []byte("ready")); err != nil {
			return err
		}
		defer os.Remove(ready)
	}
	return runner.Run(ctx, dir, op == "start --once", review.Pull, log)
}

func status(base, logs string, names []string, busy bool, out io.Writer) error {
	enabled, err := service.Enabled(base)
	if err != nil {
		return err
	}
	state := "Stopped"
	if busy {
		state = "Running"
	}
	if enabled && !busy {
		state = "Service unavailable"
	}
	t := term.New(out)
	t.Say("  %s", state)
	if settings, err := config.Current(); err == nil {
		t.Say("  %s", term.Text(settings.Provider+" · "+settings.Model))
	}
	for _, name := range names {
		t.Say("  %s", name)
	}
	data, err := home.ReadFile(logs, 1<<20)
	if err == nil && len(bytes.TrimSpace(data)) > 0 {
		lines := bytes.Split(bytes.TrimSpace(data), []byte("\n"))
		last := string(lines[len(lines)-1])
		if !strings.HasSuffix(last, "  Stopped") {
			t.Say("  %s", t.Dim(term.Text(last)))
		}
	}
	return nil
}

func connect(ctx context.Context, dir, name string, out io.Writer) error {
	t := term.New(out)
	approval, err := runner.Connect(ctx, dir, name, false)
	if errors.Is(err, runner.ErrUnapproved) && t.Interactive() && term.Interactive() {
		choice, selectErr := t.Select("Approve this machine for "+name+"?", []term.Choice{
			{Label: "Sign with SSH", Detail: "Use your GitHub administrator signing key"},
			{Label: "Request approval", Detail: "Show the public registration for the App operator"},
		}, 0, os.Stdin)
		if selectErr != nil {
			return selectErr
		}
		if choice == 0 {
			approval, err = runner.Connect(ctx, dir, name, true)
		}
	}
	if err == nil {
		t.OK("Connected", name)
	} else if approval != "" {
		t.Say("  Public approval for the App operator  %s", approval)
	}
	return err
}

func start(ctx context.Context, base, dir string, lock *os.File, out io.Writer) error {
	if err := preflight(ctx); err != nil {
		return err
	}
	ready := filepath.Join(dir, "ready")
	if err := os.Remove(ready); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := lock.Close(); err != nil {
		return err
	}
	if err := service.Start(base); err != nil {
		return err
	}
	for range 300 {
		select {
		case <-ctx.Done():
			return errors.Join(ctx.Err(), service.Stop(base))
		case <-time.After(100 * time.Millisecond):
		}
		if data, err := home.ReadFile(ready, 64); err == nil {
			if string(data) == "ready" {
				fmt.Fprintln(out, "  Diffuse started")
				return nil
			}
			break
		}
	}
	return errors.Join(errors.New("startup failed, check diffuse logs or try diffuse start --foreground"), service.Stop(base))
}
