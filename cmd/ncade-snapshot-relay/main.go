// ncade-snapshot-relay is a local-development Docker sidecar. It forwards TCP to
// one fixed snapshot database; clients cannot select a different destination.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"regexp"
	"sync"
	"syscall"
	"time"
)

func main() {
	listen := flag.String("listen", ":5432", "Container listen address")
	target := flag.String("target", "", "Owned snapshot database container")
	flag.Parse()
	if flag.NArg() != 0 || *listen != ":5432" || !regexp.MustCompile(`^ncade-local-snapshot-[0-9a-f]{32}:5432$`).MatchString(*target) {
		fmt.Fprintln(os.Stderr, "invalid local snapshot relay configuration")
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	listener, err := net.Listen("tcp", *listen)
	if err == nil {
		err = serve(ctx, listener, *target)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "local snapshot relay stopped")
		os.Exit(1)
	}
}

func serve(ctx context.Context, listener net.Listener, target string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer listener.Close()
	stop := context.AfterFunc(ctx, func() { _ = listener.Close() })
	defer stop()
	var workers sync.WaitGroup
	defer func() { cancel(); workers.Wait() }()
	slots := make(chan struct{}, 16)
	for {
		client, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		select {
		case slots <- struct{}{}:
			workers.Add(1)
			go func() {
				defer workers.Done()
				defer func() { <-slots }()
				forward(ctx, client, target)
			}()
		default:
			_ = client.Close()
		}
	}
}

func forward(ctx context.Context, client net.Conn, target string) {
	defer client.Close()
	dialer := net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	backend, err := dialer.DialContext(ctx, "tcp", target)
	if err != nil {
		return
	}
	defer backend.Close()
	stop := context.AfterFunc(ctx, func() { _ = client.Close(); _ = backend.Close() })
	defer stop()
	done := make(chan struct{}, 2)
	copyStream := func(destination, source net.Conn) {
		_, _ = io.Copy(destination, source)
		if tcp, ok := destination.(*net.TCPConn); ok {
			_ = tcp.CloseWrite()
		}
		done <- struct{}{}
	}
	go copyStream(backend, client)
	go copyStream(client, backend)
	<-done
	<-done
}
