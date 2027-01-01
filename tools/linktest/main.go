// Command linktest tries the tunnel methods between two real servers from a shell and
// prints what each one managed. It leaves nothing running on them.
//
//	linktest servers.json [method ...]
//
// servers.json: {"entry":{"host":"","port":22,"user":"root","keyFile":"","public":""},"exit":{...},"base":55500,"seconds":5}
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/mhsanaei/3x-ui/v2/links"
)

type side struct {
	Host, User, KeyFile, Public string
	Port                        int
}

func main() {
	log.SetFlags(log.Ltime)
	if len(os.Args) < 2 {
		log.Fatal("usage: linktest servers.json [method ...]")
	}
	raw, err := os.ReadFile(os.Args[1])
	check(err)
	var conf struct {
		Entry, Exit   side
		Base, Seconds int
	}
	check(json.Unmarshal(raw, &conf))
	ctx := context.Background()
	open := func(s side) (links.Runner, *links.Facts) {
		key, err := os.ReadFile(s.KeyFile)
		check(err)
		r, _, err := links.Dial(ctx, links.Server{Host: s.Host, Port: s.Port, User: s.User, Key: string(key)})
		check(err)
		f, err := links.Inspect(ctx, r)
		check(err)
		log.Printf("%s: %+v", s.Host, *f)
		return r, f
	}
	entry, ef := open(conf.Entry)
	exit, xf := open(conf.Exit)
	spec := links.BenchSpec(links.Spec{ID: 3999, Token: links.NewToken(), Base: conf.Base,
		Entry: links.Side{Public: conf.Entry.Public, Local: ef.Address}, Exit: links.Side{Public: conf.Exit.Public, Local: xf.Address}})
	defer func() {
		log.Print("cleaning up: ", links.Remove(ctx, entry, spec.ID), " ", links.Remove(ctx, exit, spec.ID))
	}()
	want := os.Args[2:]
	if len(want) == 0 {
		for _, m := range links.Methods {
			want = append(want, m.ID)
		}
	}
	for _, id := range want {
		start := time.Now()
		res, err := links.Try(ctx, entry, exit, ef, xf, spec, id, conf.Seconds)
		if err != nil {
			fmt.Printf("%-22s FAILED: %v\n", id, err)
			continue
		}
		fmt.Printf("%-22s down %7.1f  up %7.1f Mbit/s  rtt %5.1f  loaded %6.1f ms  score %6.1f  (%s)\n",
			id, res.DownMbps, res.UpMbps, res.RttMs, res.LoadedMs, links.Score(res), time.Since(start).Round(time.Second))
	}
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
