package opencode

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// OwnedServer represents a child started by this process, never an external server.
type OwnedServer struct {
	cmd  *exec.Cmd
	done chan struct{}
	once sync.Once
}

func (s *OwnedServer) Close() {
	if s == nil {
		return
	}
	s.once.Do(func() {
		_ = s.cmd.Process.Signal(os.Interrupt)
		select {
		case <-s.done:
		case <-time.After(3 * time.Second):
			_ = s.cmd.Process.Kill()
			<-s.done
		}
	})
}

// ConnectOrStart never starts a second server if the configured port is busy,
// even when the existing server rejects authentication or uses another version.
func ConnectOrStart(ctx context.Context, address, password string, spawn bool) (*Client, *OwnedServer, error) {
	client, err := New(address, password)
	if err != nil {
		return nil, nil, err
	}
	if err := client.Verify(ctx); err == nil {
		return client, nil, nil
	}
	if !spawn {
		// Keep the adapter configured; session operations will report the
		// connection or authentication error when the server becomes needed.
		return client, nil, nil
	}
	u, _ := url.Parse(address)
	conn, err := net.DialTimeout("tcp", u.Host, time.Second)
	if err == nil {
		_ = conn.Close()
		return nil, nil, errors.New("OpenCode port is occupied but the server could not be authenticated or verified")
	}
	var opErr *net.OpError
	if !errors.As(err, &opErr) || !errors.Is(err, syscallECONNREFUSED()) {
		return nil, nil, errors.New("cannot safely determine whether the OpenCode port is free")
	}
	cmd := exec.Command("opencode", "serve", "--hostname", u.Hostname(), "--port", u.Port())
	// Server output contains a generated password: never forward it to logs.
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("cannot start OpenCode: %w", err)
	}
	owned := &OwnedServer{cmd: cmd, done: make(chan struct{})}
	lines := make(chan string, 1)
	scanErrors := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(out)
		for scanner.Scan() {
			if text := scanner.Text(); strings.HasPrefix(text, "server password ") {
				select {
				case lines <- strings.TrimPrefix(text, "server password "):
				default:
				}
			}
		}
		if err := scanner.Err(); err != nil {
			scanErrors <- fmt.Errorf("read OpenCode startup output: %w", err)
		}
	}()
	go func() {
		_ = cmd.Wait()
		close(owned.done)
	}()
	var secret string
	select {
	case secret = <-lines:
	case scanErr := <-scanErrors:
		owned.Close()
		return nil, nil, scanErr
	case <-owned.done:
		return nil, nil, errors.New("OpenCode exited during startup")
	case <-ctx.Done():
		owned.Close()
		return nil, nil, ctx.Err()
	case <-time.After(15 * time.Second):
		owned.Close()
		return nil, nil, errors.New("timed out waiting for OpenCode startup")
	}
	started, err := New(address, secret)
	if err == nil {
		err = started.Verify(ctx)
	}
	if err != nil {
		owned.Close()
		return nil, nil, fmt.Errorf("started OpenCode could not be verified: %w", err)
	}
	return started, owned, nil
}
