package watch

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/arocomputer/diffuse/src/cli/term"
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
		if len(args) != 3 || args[1] != "github" || !validName(args[2]) {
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
	var lock *os.File
	child := op == "start --foreground" && os.Getenv("DIFFUSE_START_PIPE") == "3"
	if child {
		syscall.CloseOnExec(4)
		lock = os.NewFile(4, "watch")
		here, err := os.Stat(dir)
		if lock == nil || err != nil {
			return errors.New("missing startup lock")
		}
		inherited, err := lock.Stat()
		if err != nil || !os.SameFile(here, inherited) {
			return errors.New("invalid startup lock")
		}
	} else {
		lock, err = os.Open(dir)
		if err != nil {
			return err
		}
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
	m, err := load(dir)
	if err != nil {
		return err
	}
	if op == "status" {
		label := "Stopped"
		if busy {
			label = "Running"
		}
		fmt.Fprintln(out, "  "+label)
		for _, r := range m.Repos {
			fmt.Fprintln(out, "  "+r.Name)
		}
		return nil
	}
	if busy {
		return errors.New("Diffuse is running, use diffuse stop first")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if op == "connect" {
		return m.connect(ctx, dir, args[2], out)
	}
	if op == "disconnect" {
		for i, r := range m.Repos {
			if strings.EqualFold(args[2], r.Name) {
				m.Repos = append(m.Repos[:i], m.Repos[i+1:]...)
				if err := write(filepath.Join(dir, "machine.key"), m); err != nil {
					return err
				}
				fmt.Fprintln(out, "  Stopped watching "+r.Name+". Revoke its machine approval with the App operator.")
				return nil
			}
		}
		return errors.New("repository is not connected")
	}
	if !child {
		if err := os.Remove(stop); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if len(m.Repos) == 0 {
		return errors.New("run diffuse connect github OWNER/REPO first")
	}
	if _, err := config.Current(); err != nil {
		return err
	}
	if op == "start" {
		if _, err := credential(ctx); err != nil {
			return err
		}
		return detach(dir, lock, out)
	}
	return serve(ctx, cancel, m, dir, logs, out, op)
}

func serve(ctx context.Context, cancel context.CancelFunc, m machine, dir, logs string, out io.Writer, op string) error {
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
	w := runner{dir: dir, key: ed25519.NewKeyFromSeed(m.Seed), log: log}
	if os.Getenv("DIFFUSE_START_PIPE") == "3" && op == "start --foreground" {
		os.Unsetenv("DIFFUSE_START_PIPE")
		ready := os.NewFile(3, "ready")
		if ready == nil {
			return errors.New("missing startup pipe")
		}
		_, err := ready.Write([]byte{1})
		ready.Close()
		if err != nil {
			return err
		}
	}
	for _, r := range m.Repos {
		log("Watching %s", r.Name)
	}
	defer log("Stopped")
	return w.loop(ctx, m.Repos, op == "start --once")
}

func detach(dir string, lock *os.File, out io.Writer) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	rd, wr, err := os.Pipe()
	if err != nil {
		return err
	}
	defer rd.Close()
	cmd := exec.Command(exe, "start", "--foreground")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Dir = dir
	cmd.ExtraFiles = []*os.File{wr, lock}
	cmd.Env = append(os.Environ(), "DIFFUSE_START_PIPE=3")
	err = cmd.Start()
	wr.Close()
	if err != nil {
		return err
	}
	rd.SetReadDeadline(time.Now().Add(15 * time.Second))
	if _, err := io.ReadFull(rd, make([]byte, 1)); err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return errors.New("startup failed, try diffuse start --foreground")
	}
	cmd.Process.Release()
	fmt.Fprintln(out, "  Diffuse started")
	return nil
}
