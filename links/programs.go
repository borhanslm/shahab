package links

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v2/config"
)

// The engine for both processor kinds, built by build/links/build.sh: the other
// server need not have the same processor as this one, nor a way to download.
//
//go:embed all:bin
var bundled embed.FS

const frpVersion = "0.73.0"

// The checksums FRP published with that release.
var frpSums = map[string]string{
	"amd64": "9fdf16309634dcee8ef9158de71384a923b7d0ddaa9a20bce86bcbab4d79a32e",
	"arm64": "c90ec4f6d315ec016f238b30057bf1040346b3d6105ac1e09e4ac350a9cd2efa",
}

type packed struct {
	gz  []byte
	sum string // of the program itself
}

var programs struct {
	sync.Mutex
	ready map[string]*packed
}

func sumHex(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func program(ctx context.Context, name, arch string) (*packed, error) {
	programs.Lock()
	defer programs.Unlock()
	if p := programs.ready[name+arch]; p != nil {
		return p, nil
	}
	var p *packed
	var err error
	switch name {
	case "shahab":
		p, err = engine(arch)
	case "frps", "frpc":
		p, err = frp(ctx, name, arch)
	default:
		err = fmt.Errorf("unknown program %q", name)
	}
	if err != nil {
		return nil, err
	}
	if programs.ready == nil {
		programs.ready = map[string]*packed{}
	}
	programs.ready[name+arch] = p
	return p, nil
}

func engine(arch string) (*packed, error) {
	gz, err := bundled.ReadFile("bin/shahab-" + arch + ".gz")
	if err != nil {
		return nil, fmt.Errorf("this build of the panel carries no tunnel engine for %s", arch)
	}
	return unpackSum(gz)
}

func unpackSum(gz []byte) (*packed, error) {
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		return nil, err
	}
	return &packed{gz, sumHex(raw)}, nil
}

// frp is downloaded once, here, checked against the release's published checksum and
// kept; the servers get it from the panel.
func frp(ctx context.Context, name, arch string) (*packed, error) {
	dir := filepath.Join(config.GetBinFolderPath(), "frp-"+frpVersion+"-"+arch)
	if gz, err := os.ReadFile(filepath.Join(dir, name+".gz")); err == nil {
		if want, err := os.ReadFile(filepath.Join(dir, name+".sum")); err == nil {
			if p, err := unpackSum(gz); err == nil && p.sum == string(want) {
				return p, nil
			}
		}
	}
	if frpSums[arch] == "" {
		return nil, fmt.Errorf("there is no FRP for %s", arch)
	}
	base := fmt.Sprintf("frp_%s_linux_%s", frpVersion, arch)
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://github.com/fatedier/frp/releases/download/v"+frpVersion+"/"+base+".tar.gz", nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("downloading FRP: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("downloading FRP: %s", resp.Status)
	}
	archive, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, fmt.Errorf("downloading FRP: %w", err)
	}
	if sumHex(archive) != frpSums[arch] {
		return nil, fmt.Errorf("the downloaded FRP is not the one FRP published; it was thrown away")
	}
	zr, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	var found *packed
	for tr := tar.NewReader(zr); ; {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		file := strings.TrimPrefix(h.Name, base+"/")
		if file != "frps" && file != "frpc" {
			continue
		}
		raw, err := io.ReadAll(tr)
		if err != nil {
			return nil, err
		}
		var out bytes.Buffer
		zw := gzip.NewWriter(&out)
		_, _ = zw.Write(raw)
		if err := zw.Close(); err != nil {
			return nil, err
		}
		p := &packed{out.Bytes(), sumHex(raw)}
		if err := os.MkdirAll(dir, 0o755); err == nil {
			_ = os.WriteFile(filepath.Join(dir, file+".gz"), p.gz, 0o644)
			_ = os.WriteFile(filepath.Join(dir, file+".sum"), []byte(p.sum), 0o644)
		}
		if file == name {
			found = p
		}
	}
	if found == nil {
		return nil, fmt.Errorf("%s is missing from the FRP release", name)
	}
	return found, nil
}
