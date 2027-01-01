//go:build !unit && !integration

package ocppws_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/evcorehq/ocppws"
)

const (
	formatShutdown = "Shutdown: %v"
	stations       = 8
	noStations     = 0
	reasonGoingOff = "gateway stops"
	shortWait      = 50 * time.Millisecond
)

// readClose reads from a test station until the connection closes and
// returns the close status.
func readClose(t *testing.T, conn *websocket.Conn) websocket.StatusCode {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()

	for {
		_, _, err := conn.Read(ctx)
		if err != nil {
			return websocket.CloseStatus(err)
		}
	}
}

// expectGoingAway reads from a test station until the connection closes and
// checks that it closed with 1001 Going Away.
func expectGoingAway(t *testing.T, conn *websocket.Conn) {
	t.Helper()

	status := readClose(t, conn)
	if status != websocket.StatusGoingAway {
		t.Errorf(formatCloseStatus, status, websocket.StatusGoingAway)
	}
}

// readUntilClosed is a ServeFunc body: it reads until the connection
// closes and returns the error.
func readUntilClosed(ctx context.Context, conn *ocppws.Conn) error {
	for {
		_, err := conn.Read(ctx)
		if err != nil {
			//nolint:wrapcheck // The tests inspect the error that Read returns.
			return err
		}
	}
}

func dialStations(
	t *testing.T,
	server *httptest.Server,
	count int,
) []*websocket.Conn {
	t.Helper()

	conns := make([]*websocket.Conn, noStations, count)

	for range count {
		conn, _, err := dial(t, server, stationPath, dialOptions(ocpp16))
		if err != nil {
			t.Fatalf(formatDial, err)
		}

		conns = append(conns, conn)
	}

	return conns
}

func shutdown(t *testing.T, handler *ocppws.Handler) error {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()

	//nolint:wrapcheck // The tests inspect the error that Shutdown returns.
	return handler.Shutdown(ctx, int(websocket.StatusGoingAway), reasonGoingOff)
}

// TestHandlerShutdownClosesWithGoingAway checks the drain: every open
// connection closes with the caller's code, 1001 Going Away here (RFC 6455
// section 7.4.1), each Read on the CSMS side sees it, and Shutdown returns
// once every ServeFunc has returned.
func TestHandlerShutdownClosesWithGoingAway(t *testing.T) {
	t.Parallel()

	started := make(chan struct{}, stations)
	readErrs := make(chan error, stations)
	serve := func(ctx context.Context, conn *ocppws.Conn) {
		started <- struct{}{}

		readErrs <- readUntilClosed(ctx, conn)
	}

	handler := newHandler(acceptFirst, serve)

	server := httptest.NewServer(handler)
	defer server.Close()

	var closed sync.WaitGroup
	for _, conn := range dialStations(t, server, stations) {
		closed.Go(func() { expectGoingAway(t, conn) })
	}

	// Dial returns before the Handler tracks the connection: wait for Serve.
	for range stations {
		<-started
	}

	err := shutdown(t, handler)
	if err != nil {
		t.Fatalf(formatShutdown, err)
	}

	closed.Wait()
	close(readErrs)

	checkGoingAwayErrors(t, readErrs)
}

// checkGoingAwayErrors checks that each Serve call of the stations saw a
// CloseError with 1001 Going Away.
func checkGoingAwayErrors(t *testing.T, readErrs <-chan error) {
	t.Helper()

	if len(readErrs) != stations {
		t.Errorf("%d Serve calls ended, want %d", len(readErrs), stations)
	}

	for err := range readErrs {
		closeErr, ok := errors.AsType[*ocppws.CloseError](err)
		if !ok || closeErr.Code != int(websocket.StatusGoingAway) {
			t.Errorf("Read error = %v, want a CloseError with code 1001", err)
		}
	}
}

// TestHandlerShutdownRefusesNewHandshakes checks that a drained Handler
// answers 503 Service Unavailable, so a station reconnects to another node
// (OCPP-J 1.6 section 5.4).
func TestHandlerShutdownRefusesNewHandshakes(t *testing.T) {
	t.Parallel()

	handler := newHandler(acceptFirst, echo)

	server := httptest.NewServer(handler)
	defer server.Close()

	err := shutdown(t, handler)
	if err != nil {
		t.Fatalf(formatShutdown, err)
	}

	_, got, err := dial(t, server, stationPath, dialOptions(ocpp16))
	if err == nil || got.status != http.StatusServiceUnavailable {
		t.Errorf(formatStatus, got.status, http.StatusServiceUnavailable)
	}
}

// TestHandlerShutdownAsksNobody checks that a handshake after Shutdown does not
// reach Accept, so its refusal cannot hide the 503.
func TestHandlerShutdownAsksNobody(t *testing.T) {
	t.Parallel()

	handler := newHandler(
		func(context.Context, ocppws.Handshake) (string, error) {
			t.Error("Accept runs after Shutdown")

			return "", errBroken
		}, echo,
	)

	server := httptest.NewServer(handler)
	defer server.Close()

	err := shutdown(t, handler)
	if err != nil {
		t.Fatalf(formatShutdown, err)
	}

	_, got, err := dial(t, server, stationPath, dialOptions(ocpp16))
	if err == nil || got.status != http.StatusServiceUnavailable {
		t.Errorf(formatStatus, got.status, http.StatusServiceUnavailable)
	}
}

// TestHandlerShutdownWaitsForAccept checks that Shutdown waits for a handshake
// whose Accept still runs, and that the station then gets 503.
func TestHandlerShutdownWaitsForAccept(t *testing.T) {
	t.Parallel()

	asked := make(chan struct{})
	release := make(chan struct{})
	handler := newHandler(
		func(context.Context, ocppws.Handshake) (string, error) {
			close(asked)
			<-release

			return ocpp16, nil
		}, echo,
	)

	server := httptest.NewServer(handler)
	defer server.Close()

	status := make(chan int, oneHandshake)

	go func() {
		_, got, _ := dial(t, server, stationPath, dialOptions(ocpp16))
		status <- got.status
	}()

	select {
	case <-asked:
	case got := <-status:
		t.Fatalf("dial ended before Accept: status %d", got)
	}

	ctx, cancel := context.WithTimeout(t.Context(), shortWait)
	defer cancel()

	err := handler.Shutdown(ctx, int(websocket.StatusGoingAway), reasonGoingOff)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Shutdown = %v, want DeadlineExceeded", err)
	}

	close(release)

	if got := <-status; got != http.StatusServiceUnavailable {
		t.Errorf(formatStatus, got, http.StatusServiceUnavailable)
	}
}

// TestHandlerShutdownWaitsForServe checks that Shutdown waits for a
// ServeFunc that has not returned yet, and gives up when its context ends.
func TestHandlerShutdownWaitsForServe(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	release := make(chan struct{})
	serve := func(ctx context.Context, conn *ocppws.Conn) {
		close(started)

		_ = readUntilClosed(ctx, conn)

		<-release
	}

	handler := newHandler(acceptFirst, serve)

	server := httptest.NewServer(handler)
	defer server.Close()

	conn, _, err := dial(t, server, stationPath, dialOptions(ocpp16))
	if err != nil {
		t.Fatalf(formatDial, err)
	}

	go readClose(t, conn)

	// Dial returns before the Handler tracks the connection: wait for Serve.
	<-started

	ctx, cancel := context.WithTimeout(t.Context(), shortWait)
	defer cancel()

	err = handler.Shutdown(ctx, int(websocket.StatusGoingAway), reasonGoingOff)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Shutdown = %v, want DeadlineExceeded", err)
	}

	close(release)

	err = shutdown(t, handler)
	if err != nil {
		t.Errorf("second Shutdown: %v", err)
	}
}

// TestHandlerShutdownRace connects stations while Shutdown runs. Each
// station is either refused or closed with 1001, and Shutdown returns.
func TestHandlerShutdownRace(t *testing.T) {
	t.Parallel()

	handler := newHandler(acceptFirst, echo)

	server := httptest.NewServer(handler)
	defer server.Close()

	var stationsDone sync.WaitGroup
	for range stations {
		stationsDone.Go(func() {
			conn, _, err := dial(t, server, stationPath, dialOptions(ocpp16))
			if err != nil {
				return
			}

			expectGoingAway(t, conn)
		})
	}

	err := shutdown(t, handler)
	if err != nil {
		t.Errorf(formatShutdown, err)
	}

	stationsDone.Wait()
}
