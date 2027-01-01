package service

import (
	"context"
	"crypto/tls"
	mrand "math/rand"
	"net"
	"sort"
	"sync"
	"time"
)

// The site a REALITY config hides behind is asked to shake hands for every connection a
// customer opens, so how far it is from this server is added to every one of them. From
// an Iran server the usual sites abroad take twice as long as one inside the country, and
// now and then many seconds.

type coverSite struct{ dest, sni string }

func cover(host string) coverSite { return coverSite{host + ":443", host} }

// Sites inside Iran that speak TLS 1.3 with X25519 and HTTP/2, which REALITY needs.
var iranCovers = []coverSite{cover("www.digikala.com"), cover("www.aparat.com"), cover("divar.ir"), cover("snapp.ir"), cover("cafebazaar.ir"),
	cover("www.filimo.com"), cover("www.zoomit.ir"), cover("www.isna.ir"), cover("basalam.com"), cover("torob.com"), cover("www.namava.ir")}

var nearCovers struct {
	sync.Mutex
	sites []coverSite
	at    time.Time
}

// pickCover chooses the site for a new config.
func pickCover() coverSite {
	if !panelInIran() {
		t := presetRealityTargets[mrand.Intn(len(presetRealityTargets))]
		return coverSite{t.dest, t.sni}
	}
	nearCovers.Lock()
	defer nearCovers.Unlock()
	if len(nearCovers.sites) == 0 || time.Since(nearCovers.at) > 6*time.Hour {
		nearCovers.sites, nearCovers.at = fastCovers(iranCovers, coverTime), time.Now()
	}
	if len(nearCovers.sites) == 0 {
		return iranCovers[mrand.Intn(len(iranCovers))]
	}
	return nearCovers.sites[mrand.Intn(len(nearCovers.sites))]
}

// fastCovers keeps those about as fast as the fastest. Several, so that not every config
// hides behind the same one.
func fastCovers(all []coverSite, measure func(coverSite) (time.Duration, bool)) []coverSite {
	took := make([]time.Duration, len(all))
	var wg sync.WaitGroup
	for i := range all {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// The slower of two: one that is only sometimes fast is no good.
			for try := 0; try < 2; try++ {
				t, ok := measure(all[i])
				if !ok {
					took[i] = 0
					return
				}
				took[i] = max(took[i], t)
			}
		}()
	}
	wg.Wait()
	var order []int
	for i, t := range took {
		if t > 0 {
			order = append(order, i)
		}
	}
	sort.Slice(order, func(a, b int) bool { return took[order[a]] < took[order[b]] })
	var out []coverSite
	for _, i := range order {
		if len(out) >= 5 || took[i] > took[order[0]]*3/2 {
			break
		}
		out = append(out, all[i])
	}
	return out
}

// coverTime is how long a site takes to shake hands the way REALITY needs it.
func coverTime(s coverSite) (time.Duration, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	d := tls.Dialer{NetDialer: &net.Dialer{}, Config: &tls.Config{ServerName: s.sni, MinVersion: tls.VersionTLS13,
		NextProtos: []string{"h2"}, CurvePreferences: []tls.CurveID{tls.X25519}}}
	c, err := d.DialContext(ctx, "tcp", s.dest)
	if err != nil {
		return 0, false
	}
	defer c.Close()
	return time.Since(start), c.(*tls.Conn).ConnectionState().NegotiatedProtocol == "h2"
}
