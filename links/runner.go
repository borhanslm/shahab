// Package links builds and runs the tunnels between an Iran server and the foreign
// servers behind it. It reaches the servers over SSH (or runs here, when the panel
// sits on one of them), installs what a tunnel needs, and measures it.
package links

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// Server is a machine the panel manages.
type Server struct {
	Name     string
	Host     string
	Port     int
	User     string
	Key      string // private key, PEM
	Password string
	// HostKey is the machine's own key in authorized_keys form, pinned the first
	// time it is seen. A different one later is refused.
	HostKey string
	// Local is the machine the panel itself runs on.
	Local bool
}

// Runner runs things on one server.
type Runner interface {
	// Run feeds the script to bash and returns what it printed.
	Run(ctx context.Context, script string) (string, error)
	// Put writes a file in one step, so a reader never sees half of it.
	Put(ctx context.Context, path string, data []byte, mode os.FileMode) error
	Close() error
}

// ErrHostKey is a server that answers with another key than the pinned one.
var ErrHostKey = errors.New("the server's identity changed: it does not hold the key it had before")

// Dial connects to a server. It returns the key the server showed, for pinning.
func Dial(ctx context.Context, s Server) (Runner, string, error) {
	if s.Local {
		return localRunner{}, "", nil
	}
	var auth []ssh.AuthMethod
	if s.Key != "" {
		signer, err := ssh.ParsePrivateKey([]byte(s.Key))
		if err != nil {
			return nil, "", fmt.Errorf("the private key is not readable: %w", err)
		}
		auth = append(auth, ssh.PublicKeys(signer))
	}
	if s.Password != "" {
		auth = append(auth, ssh.Password(s.Password),
			ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range answers {
					answers[i] = s.Password
				}
				return answers, nil
			}))
	}
	seen := ""
	conf := &ssh.ClientConfig{User: s.User, Auth: auth, Timeout: 15 * time.Second,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			seen = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
			if s.HostKey != "" && seen != s.HostKey {
				return ErrHostKey
			}
			return nil
		}}
	if s.HostKey != "" {
		// Ask for the kind of key that is pinned, or a server with several could
		// show another of its own and look like a stranger.
		if key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(s.HostKey)); err == nil {
			conf.HostKeyAlgorithms = []string{key.Type()}
			if key.Type() == ssh.KeyAlgoRSA {
				conf.HostKeyAlgorithms = []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA}
			}
		}
	}
	addr := net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
	d := net.Dialer{Timeout: 15 * time.Second, KeepAlive: 15 * time.Second}
	tcp, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, "", fmt.Errorf("%s does not answer: %w", addr, err)
	}
	_ = tcp.SetDeadline(time.Now().Add(25 * time.Second))
	conn, chans, reqs, err := ssh.NewClientConn(tcp, addr, conf)
	if err != nil {
		tcp.Close()
		if errors.Is(err, ErrHostKey) || strings.Contains(err.Error(), ErrHostKey.Error()) {
			return nil, seen, ErrHostKey
		}
		return nil, seen, fmt.Errorf("signing in to %s: %w", addr, err)
	}
	_ = tcp.SetDeadline(time.Time{})
	r := &sshRunner{client: ssh.NewClient(conn, chans, reqs), sudo: s.User != "root"}
	go r.keepAlive()
	return r, seen, nil
}

type sshRunner struct {
	client *ssh.Client
	sudo   bool
	once   sync.Once
}

func (r *sshRunner) keepAlive() {
	for {
		time.Sleep(20 * time.Second)
		if _, _, err := r.client.SendRequest("keepalive@openssh.com", true, nil); err != nil {
			r.Close()
			return
		}
	}
}

func (r *sshRunner) Close() error {
	var err error
	r.once.Do(func() { err = r.client.Close() })
	return err
}

func (r *sshRunner) exec(ctx context.Context, command string, stdin io.Reader) (string, error) {
	sess, err := r.client.NewSession()
	if err != nil {
		return "", err
	}
	defer sess.Close()
	var out, errs bytes.Buffer
	sess.Stdin, sess.Stdout, sess.Stderr = stdin, &out, &errs
	if r.sudo {
		command = "sudo -n " + command
	}
	done := make(chan error, 1)
	go func() { done <- sess.Run(command) }()
	select {
	case err = <-done:
	case <-ctx.Done():
		_ = sess.Signal(ssh.SIGTERM)
		return out.String(), ctx.Err()
	}
	return out.String(), explain(err, errs.String())
}

func explain(err error, stderr string) error {
	if err == nil {
		return nil
	}
	if s := lastLines(stderr, 3); s != "" {
		return fmt.Errorf("%s (%w)", s, err)
	}
	return err
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(strings.Join(lines[max(0, len(lines)-n):], "; "))
}

func (r *sshRunner) Run(ctx context.Context, script string) (string, error) {
	return r.exec(ctx, "bash -s", strings.NewReader(script))
}

func (r *sshRunner) Put(ctx context.Context, path string, data []byte, mode os.FileMode) error {
	_, err := r.exec(ctx, "bash -c "+quote(putScript(path, mode)), bytes.NewReader(data))
	return err
}

func putScript(path string, mode os.FileMode) string {
	tmp := path + ".new"
	return fmt.Sprintf("set -e; mkdir -p \"$(dirname %s)\"; umask 077; cat > %s; chmod %o %s; mv -f %s %s",
		quote(path), quote(tmp), mode, quote(tmp), quote(tmp), quote(path))
}

// quote makes one shell word of s.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

type localRunner struct{}

func (localRunner) Close() error { return nil }

func (localRunner) Run(ctx context.Context, script string) (string, error) {
	return runLocal(exec.CommandContext(ctx, "bash", "-s"), strings.NewReader(script))
}

func (localRunner) Put(ctx context.Context, path string, data []byte, mode os.FileMode) error {
	_, err := runLocal(exec.CommandContext(ctx, "bash", "-c", putScript(path, mode)), bytes.NewReader(data))
	return err
}

func runLocal(cmd *exec.Cmd, stdin io.Reader) (string, error) {
	var out, errs bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, &out, &errs
	cmd.WaitDelay = 5 * time.Second
	err := cmd.Run()
	return out.String(), explain(err, errs.String())
}

// NewToken makes the secret the two ends of a link share.
func NewToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// PostFrom makes a server send one JSON document to an address and gives what came back.
// Neither is on a command line, where other users of the server could read them.
func PostFrom(ctx context.Context, r Runner, url string, body []byte) ([]byte, error) {
	out, err := r.Run(ctx, fmt.Sprintf(`exec curl -sS -m 15 -K - <<'SHAHAB_END'
url = %s
request = "POST"
header = "Content-Type: application/json"
data-binary = %s
SHAHAB_END
`, strconv.Quote(url), curlQuote(string(body))))
	return []byte(out), err
}

// curlQuote writes a value for curl's configuration file.
func curlQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`).Replace(s) + `"`
}
