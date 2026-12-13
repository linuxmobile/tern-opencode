package acp

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"
)

func TestCloseHandlerOnEOF(t *testing.T) {
	clientIn, serverOut := io.Pipe()
	drainIn, clientOut := io.Pipe()
	go func() { _, _ = io.Copy(io.Discard, drainIn) }()
	closed := make(chan struct{}, 1)
	client := newPipeClient(clientIn, clientOut)
	client.SetCloseHandler(func() { closed <- struct{}{} })

	callErr := make(chan error, 1)
	go func() {
		_, err := client.call(context.Background(), "initialize", nil)
		callErr <- err
	}()

	if err := serverOut.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("close handler not called")
	}
	select {
	case err := <-callErr:
		if !errors.Is(err, ErrClosed) {
			t.Fatalf("pending call err = %v, want ErrClosed", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("pending call not failed")
	}
}
