package dbusconn

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestDialChecksUIDBeforeAuthentication(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "manager")
	listener, err := net.Listen("unix", socket)
	testutil.NoError(t, err)
	defer listener.Close()
	wrong := os.Geteuid() + 1
	if bus, err := dial(t.Context(), socket, &wrong); !errors.Is(err, os.ErrPermission) {
		if bus != nil {
			bus.Close()
		}
		t.Fatalf("accepted the wrong manager UID: %v", err)
	}
	peer, err := listener.Accept()
	testutil.NoError(t, err)
	defer peer.Close()
	testutil.NoError(t, peer.SetReadDeadline(time.Now().Add(time.Second)))
	if n, err := peer.Read(make([]byte, 1)); n != 0 || err != io.EOF {
		t.Fatalf("sent authentication data to an untrusted endpoint: %d, %v", n, err)
	}
}

func TestOpenUserStopsDuringAuthentication(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "manager")
	listener, err := net.Listen("unix", socket)
	testutil.NoError(t, err)
	defer listener.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		bus, err := OpenUser(ctx, socket)
		if bus != nil {
			bus.Close()
		}
		done <- err
	}()
	peer, err := listener.Accept()
	testutil.NoError(t, err)
	defer peer.Close()
	testutil.NoError(t, peer.SetReadDeadline(time.Now().Add(time.Second)))
	_, err = io.ReadFull(peer, make([]byte, 1))
	testutil.NoError(t, err)
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("interrupted authentication succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("canceled authentication kept waiting for the manager")
	}
}
