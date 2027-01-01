// Command shahab is one end of the panel's tunnel. The panel installs it on both
// servers and writes its configuration; see package shahab.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/mhsanaei/3x-ui/v2/shahab"
)

const usage = `usage:
  shahab run <config.json> <control.sock>
  shahab check <config.json>
  shahab ctl <control.sock> '{"cmd":"status"}'
  shahab benchd <addr> <secret> <lifetime seconds>
  shahab bench <addr> <secret> <seconds> <streams>
  shahab exit <config.json>
  shahab version`

func main() {
	log.SetFlags(0) // journald stamps the lines
	args := os.Args[1:]
	var err error
	switch {
	case len(args) == 3 && args[0] == "run":
		err = run(args[1], args[2])
	case len(args) == 2 && args[0] == "check":
		_, err = shahab.LoadConfig(args[1])
	case len(args) == 3 && args[0] == "ctl":
		err = ctl(args[1], args[2])
	case len(args) == 4 && args[0] == "benchd":
		life, _ := strconv.Atoi(args[3])
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(min(max(life, 1), 3600))*time.Second)
		defer cancel()
		err = shahab.ServeBenchPort(ctx, args[1], args[2])
	case len(args) == 5 && args[0] == "bench":
		seconds, _ := strconv.Atoi(args[3])
		streams, _ := strconv.Atoi(args[4])
		var res *shahab.BenchResult
		if res, err = shahab.BenchPort(context.Background(), args[1], args[2], seconds, streams); err == nil {
			err = json.NewEncoder(os.Stdout).Encode(res)
		}
	case len(args) == 2 && args[0] == "exit":
		var cfg *shahab.EgressConfig
		if cfg, err = shahab.LoadEgress(args[1]); err == nil {
			ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()
			err = shahab.ServeEgress(ctx, cfg)
		}
	case len(args) == 1 && args[0] == "version":
		fmt.Println(shahab.Version)
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func run(path, socket string) error {
	cfg, err := shahab.LoadConfig(path)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	d, err := shahab.Start(ctx, cfg)
	if err != nil {
		return err
	}
	reload := func() error {
		next, err := shahab.LoadConfig(path)
		if err != nil {
			return err
		}
		return d.Reload(next)
	}
	d.OnReload = reload
	if err := d.ServeControl(socket); err != nil {
		return err
	}
	log.Printf("link %s is running as the %s", cfg.ID, cfg.Role)
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-hup:
			if err := reload(); err != nil {
				log.Printf("reload: %v", err)
			} else {
				log.Print("reloaded")
			}
		}
	}
}

func ctl(socket, request string) error {
	if !json.Valid([]byte(request)) {
		return fmt.Errorf("the request is not JSON")
	}
	c, err := net.Dial("unix", socket)
	if err != nil {
		return err
	}
	defer c.Close()
	if _, err := io.WriteString(c, request+"\n"); err != nil {
		return err
	}
	_, err = io.Copy(os.Stdout, c)
	return err
}
