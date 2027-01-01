package service

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/mhsanaei/3x-ui/v2/database"
	"github.com/mhsanaei/3x-ui/v2/database/model"
	"github.com/mhsanaei/3x-ui/v2/links"
	"github.com/mhsanaei/3x-ui/v2/logger"
	"github.com/mhsanaei/3x-ui/v2/shahab"
	"github.com/mhsanaei/3x-ui/v2/util/common"
	"github.com/mhsanaei/3x-ui/v2/util/secure"
)

// LinkService keeps the tunnels between the servers running: it installs them over
// SSH, tests the methods, watches them and moves to another method when one dies.
type LinkService struct {
	inbounds InboundService
	settings SettingService
}

// MethodResult is one method's last speed test.
type MethodResult struct {
	*shahab.BenchResult
	Score float64 `json:"score"`
	Error string  `json:"error,omitempty"`
	At    int64   `json:"at"`
}

// LinkJob is the work going on for a link, as the page shows it.
type LinkJob struct {
	Step    string `json:"step"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Running bool   `json:"running"`
	Error   string `json:"error"`
}

// LinkState is what is known about a link right now.
type LinkState struct {
	Up      bool           `json:"up"`
	Method  string         `json:"method"`
	Engine  *shahab.Status `json:"engine,omitempty"`
	Error   string         `json:"error,omitempty"`
	Carried []int          `json:"carried"`
	Skipped []SkippedPort  `json:"skipped"`
	At      int64          `json:"at"`
	fails   int
}

// SkippedPort is a config the link cannot carry, and why.
type SkippedPort struct {
	Port   int    `json:"port"`
	Name   string `json:"name"`
	Reason string `json:"reason"` // closed | taken
}

var linkRun = struct {
	sync.Mutex
	runners map[int]links.Runner
	jobs    map[int]*LinkJob
	states  map[int]*LinkState
	busy    map[int]*sync.Mutex
	hosts   map[int]string // carried port -> the address users reach it at
	hostsAt time.Time
}{runners: map[int]links.Runner{}, jobs: map[int]*LinkJob{}, states: map[int]*LinkState{}, busy: map[int]*sync.Mutex{}}

// ---- servers --------------------------------------------------------------

// PublicKey is the line to put into a server's authorized_keys. The private half
// stays in this panel's database, sealed.
func (s *LinkService) PublicKey() (string, error) {
	signer, _, err := s.ownKey()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))) + " shahab-panel", nil
}

var ownKeyLock sync.Mutex

func (s *LinkService) ownKey() (ssh.Signer, string, error) {
	ownKeyLock.Lock()
	defer ownKeyLock.Unlock()
	sealed, err := s.settings.getString("linkSshKey")
	if err != nil {
		return nil, "", err
	}
	key := secure.Decrypt(sealed)
	if key == "" {
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, "", err
		}
		block, err := ssh.MarshalPrivateKey(priv, "shahab-panel")
		if err != nil {
			return nil, "", err
		}
		key = string(pem.EncodeToMemory(block))
		if sealed, err = secure.Encrypt(key); err != nil {
			return nil, "", err
		}
		if err := s.settings.saveSetting("linkSshKey", sealed); err != nil {
			return nil, "", err
		}
	}
	signer, err := ssh.ParsePrivateKey([]byte(key))
	return signer, key, err
}

// Servers lists the servers.
func (s *LinkService) Servers() ([]model.LinkServer, error) {
	var rows []model.LinkServer
	err := database.GetDB().Order("id").Find(&rows).Error
	for i := range rows {
		rows[i].HasSecret = rows[i].Secret != ""
	}
	return rows, err
}

func (s *LinkService) server(id int) (*model.LinkServer, error) {
	row := &model.LinkServer{}
	if err := database.GetDB().First(row, id).Error; err != nil {
		return nil, errors.New("the server is not in the list any more")
	}
	return row, nil
}

// SaveServer adds or changes a server. An empty secret keeps the stored one; "-"
// goes back to the panel's own key.
func (s *LinkService) SaveServer(in *model.LinkServer, secret string) (*model.LinkServer, error) {
	in.Name, in.Host, in.Public, in.User = strings.TrimSpace(in.Name), strings.TrimSpace(in.Host), strings.TrimSpace(in.Public), strings.TrimSpace(in.User)
	if in.Role != "iran" {
		in.Role = "foreign"
	}
	if in.Port == 0 {
		in.Port = 22
	}
	if in.User == "" {
		in.User = "root"
	}
	if in.Port < 1 || in.Port > 65535 {
		return nil, errors.New("the SSH port is out of range")
	}
	if !in.Local && !bareHost(in.Host) {
		return nil, errors.New("the address must be an IP or a host name, without a port")
	}
	if in.Public != "" && !bareHost(in.Public) {
		return nil, errors.New("the public address must be an IP or a host name, without a port")
	}
	if _, err := parsePortSet(in.UserPorts); err != nil {
		return nil, err
	}
	if in.Name == "" {
		in.Name = in.Host
	}
	db := database.GetDB()
	old := &model.LinkServer{}
	if in.Id > 0 {
		var err error
		if old, err = s.server(in.Id); err != nil {
			return nil, err
		}
		in.Secret, in.HostKey, in.Facts, in.CreatedAt = old.Secret, old.HostKey, old.Facts, old.CreatedAt
		if in.Host != old.Host || in.Port != old.Port {
			in.HostKey = "" // another machine, or the same one behind another door
		}
	} else {
		in.CreatedAt = time.Now().UnixMilli()
	}
	switch secret = strings.TrimSpace(secret); secret {
	case "":
	case "-":
		in.Secret = ""
	default:
		sealed, err := secure.Encrypt(secret + "\n")
		if err != nil {
			return nil, err
		}
		in.Secret = sealed
	}
	in.Error = ""
	dropRunner(in.Id)
	return in, db.Save(in).Error
}

// DeleteServer forgets a server no link uses.
func (s *LinkService) DeleteServer(id int) error {
	var n int64
	db := database.GetDB()
	if err := db.Model(&model.Link{}).Where("entry_id = ? OR exit_id = ?", id, id).Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return errors.New("a tunnel still uses this server; delete the tunnel first")
	}
	dropRunner(id)
	return db.Delete(&model.LinkServer{}, id).Error
}

// TestServer connects and reads what the server is.
func (s *LinkService) TestServer(ctx context.Context, id int) (*model.LinkServer, error) {
	dropRunner(id)
	_, _, err := s.connect(ctx, id)
	row, rerr := s.server(id)
	if rerr != nil {
		return nil, rerr
	}
	return row, err
}

func bareHost(h string) bool {
	return h != "" && (net.ParseIP(h) != nil || !strings.ContainsAny(h, ":/?#@ \t'\"`$;&|<>\\"))
}

func dropRunner(id int) {
	linkRun.Lock()
	r := linkRun.runners[id]
	delete(linkRun.runners, id)
	linkRun.Unlock()
	if r != nil {
		retire(r)
	}
}

// retire closes a connection once whoever may still be using it, a speed test of many
// minutes for one, is done with it.
func retire(r links.Runner) { time.AfterFunc(30*time.Minute, func() { r.Close() }) }

// connect gives a working connection to a server and its current facts.
func (s *LinkService) connect(ctx context.Context, id int) (links.Runner, *links.Facts, error) {
	row, err := s.server(id)
	if err != nil {
		return nil, nil, err
	}
	r, f, err := s.dial(ctx, row)
	changes := map[string]any{"error": "", "seen_at": time.Now().UnixMilli(), "host_key": row.HostKey}
	if err != nil {
		changes = map[string]any{"error": err.Error()}
	} else if raw, merr := json.Marshal(f); merr == nil {
		changes["facts"] = string(raw)
	}
	if dberr := database.GetDB().Model(&model.LinkServer{}).Where("id = ?", id).Updates(changes).Error; dberr != nil {
		logger.Warning("saving what is known of server ", row.Name, ": ", dberr)
	}
	return r, f, err
}

func (s *LinkService) dial(ctx context.Context, row *model.LinkServer) (links.Runner, *links.Facts, error) {
	linkRun.Lock()
	r := linkRun.runners[row.Id]
	linkRun.Unlock()
	if r != nil {
		quick, cancel := context.WithTimeout(ctx, 12*time.Second)
		f, err := links.Inspect(quick, r)
		cancel()
		if err == nil {
			return r, f, nil
		}
		dropRunner(row.Id)
	}
	conf := links.Server{Name: row.Name, Host: row.Host, Port: row.Port, User: row.User, HostKey: row.HostKey, Local: row.Local}
	if !row.Local {
		if secret := secure.Decrypt(row.Secret); strings.Contains(secret, "PRIVATE KEY") {
			conf.Key = secret
		} else if secret != "" {
			conf.Password = strings.TrimSuffix(secret, "\n")
		} else {
			_, key, err := s.ownKey()
			if err != nil {
				return nil, nil, err
			}
			conf.Key = key
		}
	}
	abroad := row.Role == "foreign" && !row.Local && panelInIran()
	if abroad {
		r = links.ViaSideDoor(ctx, conf, row.Id)
	}
	seen := row.HostKey
	if r == nil {
		var err error
		if r, seen, err = links.Dial(ctx, conf); err != nil {
			return nil, nil, err
		}
		if abroad && !links.Carries(ctx, r) {
			r.Close()
			conf.HostKey = seen
			if r, err = links.OpenSideDoor(ctx, conf, row.Id); err != nil {
				return nil, nil, err
			}
		}
	}
	f, err := links.Inspect(ctx, r)
	if err != nil {
		r.Close()
		return nil, nil, err
	}
	if row.HostKey == "" {
		row.HostKey = seen
	}
	linkRun.Lock()
	if old := linkRun.runners[row.Id]; old != nil {
		retire(old)
	}
	linkRun.runners[row.Id] = r
	linkRun.Unlock()
	return r, f, nil
}

// panelInIran says whether this panel sits on an Iran server.
func panelInIran() bool {
	var n int64
	database.GetDB().Model(&model.LinkServer{}).Where("local = ? AND role = ?", true, "iran").Count(&n)
	return n > 0
}

// ---- links ----------------------------------------------------------------

// Links lists the links.
func (s *LinkService) Links() ([]model.Link, error) {
	var rows []model.Link
	return rows, database.GetDB().Order("id").Find(&rows).Error
}

func (s *LinkService) link(id int) (*model.Link, error) {
	row := &model.Link{}
	if err := database.GetDB().First(row, id).Error; err != nil {
		return nil, errors.New("the tunnel is not in the list any more")
	}
	return row, nil
}

// Job and State report on a link for the page.
func (s *LinkService) Job(id int) *LinkJob {
	linkRun.Lock()
	defer linkRun.Unlock()
	if j := linkRun.jobs[id]; j != nil {
		c := *j
		return &c
	}
	return nil
}

func (s *LinkService) State(id int) *LinkState {
	linkRun.Lock()
	defer linkRun.Unlock()
	if st := linkRun.states[id]; st != nil {
		c := *st
		return &c
	}
	return nil
}

func list[T any](raw string) []T {
	var out []T
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func asJSON(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return "null"
	}
	return string(raw)
}

// SaveLink adds or changes a link. The change reaches the servers with Deploy.
func (s *LinkService) SaveLink(in *model.Link) (*model.Link, error) {
	in.Name = strings.TrimSpace(in.Name)
	entry, err := s.server(in.EntryId)
	if err != nil {
		return nil, err
	}
	exit, err := s.server(in.ExitId)
	if err != nil {
		return nil, err
	}
	if entry.Id == exit.Id {
		return nil, errors.New("a tunnel needs two different servers")
	}
	if entry.Role != "iran" || exit.Role != "foreign" {
		return nil, errors.New("users enter at an Iran server and leave at a foreign one")
	}
	if in.AllInbounds && !exit.Local && !entry.Local {
		return nil, errors.New("this panel is on neither of the two servers, so its configs cannot use the tunnel; add the ports by hand")
	}
	if in.Base == 0 {
		in.Base = 55500
	}
	if in.Base < 1024 || in.Base > 65500 {
		return nil, errors.New("the tunnel's port is out of range")
	}
	methods := list[string](in.Methods)
	for _, id := range methods {
		if _, ok := links.MethodByID(id); !ok {
			return nil, fmt.Errorf("unknown method %q", id)
		}
	}
	if !in.Auto && len(methods) == 0 {
		return nil, errors.New("choose at least one method, or let the panel choose")
	}
	seen := map[int]bool{}
	ports := list[shahab.Port](in.Ports)
	for i := range ports {
		p := &ports[i]
		if p.Target == "" {
			p.Target = fmt.Sprintf("127.0.0.1:%d", p.Port)
		}
		host, port, err := net.SplitHostPort(p.Target)
		n, _ := strconv.Atoi(port)
		if p.Port < 1 || p.Port > 65535 || seen[p.Port] || err != nil || n < 1 || n > 65535 || !bareHost(host) {
			return nil, fmt.Errorf("port %d: it is repeated, out of range, or its target is not host:port", p.Port)
		}
		if p.Port >= in.Base && p.Port < in.Base+links.BasePorts {
			return nil, fmt.Errorf("port %d belongs to the tunnel itself", p.Port)
		}
		seen[p.Port] = true
		if !p.TCP && !p.UDP {
			p.TCP, p.UDP = true, true
		}
	}
	in.Methods, in.Ports = asJSON(orEmpty(methods)), asJSON(orEmpty(ports))
	if in.Name == "" {
		in.Name = entry.Name + " - " + exit.Name
	}
	db := database.GetDB()
	var others []model.Link
	if err := db.Where("id <> ?", in.Id).Find(&others).Error; err != nil {
		return nil, err
	}
	for _, o := range others {
		if (o.EntryId == in.EntryId || o.ExitId == in.ExitId) && in.Base > o.Base-links.BasePorts && in.Base < o.Base+links.BasePorts {
			return nil, fmt.Errorf("the tunnel %q already uses the ports around %d on the same server; take another number", o.Name, in.Base)
		}
	}
	if in.Id > 0 {
		old, err := s.link(in.Id)
		if err != nil {
			return nil, err
		}
		if old.EntryId != in.EntryId || old.ExitId != in.ExitId {
			return nil, errors.New("the servers of a tunnel cannot be changed; make a new one and delete this one")
		}
		in.Token, in.Running, in.Results, in.CreatedAt, in.TestedAt, in.Enable = old.Token, old.Running, old.Results, old.CreatedAt, old.TestedAt, old.Enable
	} else {
		if in.Token, err = secure.Encrypt(links.NewToken()); err != nil {
			return nil, err
		}
		in.Running, in.Results, in.CreatedAt = "[]", "{}", time.Now().UnixMilli()
	}
	in.ChangedAt = time.Now().UnixMilli()
	defer forgetLinkHosts()
	return in, db.Save(in).Error
}

func orEmpty[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

// start runs one piece of work for a link in the background; a link does one thing
// at a time.
func (s *LinkService) start(id int, work func(ctx context.Context, step func(string, int, int)) error) error {
	linkRun.Lock()
	if j := linkRun.jobs[id]; j != nil && j.Running {
		linkRun.Unlock()
		return errors.New("something is already running for this tunnel; wait for it to finish")
	}
	job := &LinkJob{Running: true}
	linkRun.jobs[id] = job
	lock := linkLock(id)
	linkRun.Unlock()
	go func() {
		lock.Lock()
		defer lock.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Minute)
		defer cancel()
		err := func() (err error) {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("internal error: %v", r)
				}
			}()
			return work(ctx, func(step string, done, total int) {
				linkRun.Lock()
				job.Step, job.Done, job.Total = step, done, total
				linkRun.Unlock()
			})
		}()
		linkRun.Lock()
		job.Running = false
		if err != nil {
			job.Error = err.Error()
		}
		linkRun.Unlock()
		msg := ""
		if err != nil {
			msg = err.Error()
			logger.Warning("tunnel ", id, ": ", err)
		}
		database.GetDB().Model(&model.Link{}).Where("id = ?", id).Update("error", msg)
		forgetLinkHosts()
	}()
	return nil
}

// linkLock needs linkRun held.
func linkLock(id int) *sync.Mutex {
	if linkRun.busy[id] == nil {
		linkRun.busy[id] = &sync.Mutex{}
	}
	return linkRun.busy[id]
}

type linkEnds struct {
	link        *model.Link
	entry, exit *model.LinkServer
	in, out     links.Runner
	inF, outF   *links.Facts
}

func (s *LinkService) ends(ctx context.Context, id int) (*linkEnds, error) {
	l, err := s.link(id)
	if err != nil {
		return nil, err
	}
	e := &linkEnds{link: l}
	if e.in, e.inF, err = s.connect(ctx, l.EntryId); err != nil {
		return nil, fmt.Errorf("Iran server: %w", err)
	}
	if e.out, e.outF, err = s.connect(ctx, l.ExitId); err != nil {
		return nil, fmt.Errorf("foreign server: %w", err)
	}
	if e.entry, err = s.server(l.EntryId); err != nil {
		return nil, err
	}
	e.exit, err = s.server(l.ExitId)
	return e, err
}

func publicOf(row *model.LinkServer, f *links.Facts) string {
	switch {
	case row.Public != "":
		return row.Public
	case !row.Local && row.Host != "":
		return row.Host
	}
	if ip := net.ParseIP(f.Address); ip != nil && !ip.IsPrivate() {
		return f.Address
	}
	if ip := cachedPublicIPv4(); ip != "" {
		return ip
	}
	return f.Address
}

// tunnelAddress is publicOf as a number, which the kernel's tunnels need. A name given to
// users may also point somewhere else, at a CDN for one, so for the panel's own server
// what the internet sees of it comes first.
func tunnelAddress(row *model.LinkServer, f *links.Facts) string {
	name := publicOf(row, f)
	if net.ParseIP(name) != nil {
		return name
	}
	if row.Local {
		if ip := cachedPublicIPv4(); ip != "" {
			return ip
		}
	} else if net.ParseIP(row.Host) != nil {
		return row.Host
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", name); err == nil && len(ips) > 0 {
		return ips[0].String()
	}
	return name
}

func (s *LinkService) spec(e *linkEnds) *links.Spec {
	weights := map[string]int{}
	for id, r := range results(e.link) {
		if r.BenchResult != nil {
			weights[id] = max(1, int(r.Score))
		}
	}
	return &links.Spec{Egress: e.entry.Local && e.link.AllInbounds, ID: e.link.Id, Token: secure.Decrypt(e.link.Token), Base: e.link.Base, Balance: e.link.Balance, SNI: e.link.SNI,
		Entry: links.Side{Public: tunnelAddress(e.entry, e.inF), Local: e.inF.Address}, Exit: links.Side{Public: tunnelAddress(e.exit, e.outF), Local: e.outF.Address},
		Weights: weights}
}

func results(l *model.Link) map[string]MethodResult {
	out := map[string]MethodResult{}
	_ = json.Unmarshal([]byte(l.Results), &out)
	return out
}

// Setup brings a link up, after testing the methods when asked to or when there is
// nothing to go by.
func (s *LinkService) Setup(id int, test bool) error {
	return s.start(id, func(ctx context.Context, step func(string, int, int)) error {
		step("connect", 0, 0)
		e, err := s.ends(ctx, id)
		if err != nil {
			return err
		}
		if test {
			if err := s.testMethods(ctx, e, step); err != nil {
				return err
			}
		}
		step("install", 0, 0)
		return s.deploy(ctx, e, nil)
	})
}

// allowed lists the methods a link may use, in the order to try them.
func allowedMethods(l *model.Link) []string {
	if !l.Auto {
		return list[string](l.Methods)
	}
	var out []string
	for _, m := range links.Methods {
		if m.Encrypted || !l.Encrypted {
			out = append(out, m.ID)
		}
	}
	return out
}

// testMethods measures every method the link may use. While it runs, the link itself
// does not: both need the same ports.
func (s *LinkService) testMethods(ctx context.Context, e *linkEnds, step func(string, int, int)) error {
	spec := links.BenchSpec(*s.spec(e))
	spec.Egress = false // only the test's own port
	found := results(e.link)
	var own, others []string
	for _, id := range allowedMethods(e.link) {
		if m, _ := links.MethodByID(id); m.Engine == "shahab" {
			own = append(own, id)
		} else {
			others = append(others, id)
		}
	}
	total, done := len(own)+len(others), 0
	record := func(id string, r *shahab.BenchResult, err error) {
		res := MethodResult{BenchResult: r, Score: links.Score(r), At: time.Now().UnixMilli()}
		if err != nil {
			res.BenchResult, res.Score, res.Error = nil, 0, err.Error()
		}
		found[id] = res
		done++
		e.link.Results = asJSON(found)
		database.GetDB().Model(&model.Link{}).Where("id = ?", e.link.Id).Updates(map[string]any{"results": e.link.Results, "tested_at": time.Now().UnixMilli()})
	}
	if len(own) > 0 {
		step("install", done, total)
		in, out, err := links.Render(spec, own)
		if err != nil {
			return err
		}
		if err := links.Prepare(ctx, e.in, e.inF, in.Needs); err != nil {
			return fmt.Errorf("Iran server: %w", err)
		}
		if err := links.Prepare(ctx, e.out, e.outF, out.Needs); err != nil {
			return fmt.Errorf("foreign server: %w", err)
		}
		if err := links.ApplyBoth(ctx, e.in, e.out, spec.ID, in, out); err != nil {
			return err
		}
		// The paths come up side by side; the slow ones get a moment.
		var st shahab.Status
		for i := 0; i < 8; i++ {
			time.Sleep(time.Second)
			if links.Control(ctx, e.in, spec.ID, shahab.Request{Cmd: "status"}, &st) == nil && !slices.ContainsFunc(st.Paths, func(p shahab.PathStatus) bool { return !p.Up }) {
				break
			}
		}
		for _, id := range own {
			step(id, done, total)
			if p := pathOf(&st, id); p != nil && !p.Up {
				record(id, nil, errors.New(orText(p.Error, "no answer")))
				continue
			}
			res := &shahab.BenchResult{}
			err := links.Control(ctx, e.in, spec.ID, shahab.Request{Cmd: "bench", Path: id, Seconds: 5, Streams: 8}, res)
			record(id, res, err)
		}
	}
	for _, id := range others {
		step(id, done, total)
		res, err := links.Try(ctx, e.in, e.out, e.inF, e.outF, spec, id, 5)
		record(id, res, err)
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	if len(ranked(e.link)) == 0 {
		_ = links.Remove(ctx, e.in, spec.ID)
		_ = links.Remove(ctx, e.out, spec.ID)
		return errors.New("no method got through between these two servers; the reasons are in the table")
	}
	return nil
}

func orText(s, other string) string {
	if s == "" {
		return other
	}
	return s
}

func pathOf(st *shahab.Status, name string) *shahab.PathStatus {
	for i := range st.Paths {
		if st.Paths[i].Name == name {
			return &st.Paths[i]
		}
	}
	return nil
}

// ranked lists the allowed methods that work, best first. Nothing tested yet means
// the built-in order.
func ranked(l *model.Link) []string {
	ids := allowedMethods(l)
	res := results(l)
	if len(res) == 0 {
		return ids
	}
	if !l.Auto {
		return ids // the operator's order is the operator's order
	}
	out := []string{}
	for _, id := range ids {
		if r, ok := res[id]; ok && r.Error == "" && r.Score > 0 {
			out = append(out, id)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return res[out[i]].Score > res[out[j]].Score })
	return out
}

// groups splits an order into what can be installed together. Our own engine holds
// several methods at once and moves between them by itself within seconds, so another
// engine has to be clearly faster to go before it.
func groups(l *model.Link) [][]string {
	order, res := ranked(l), results(l)
	var own []string
	var out [][]string
	ownAt, best := -1, 0.0
	for _, id := range order {
		m, _ := links.MethodByID(id)
		if m.Engine != "shahab" {
			out = append(out, []string{id})
			continue
		}
		if own == nil {
			best = res[id].Score
			ownAt = len(out)
			out = append(out, nil)
		}
		own = append(own, id)
	}
	if ownAt < 0 {
		return out
	}
	out[ownAt] = own
	for l.Auto && ownAt > 0 && res[out[ownAt-1][0]].Score < best*1.15 {
		out[ownAt-1], out[ownAt] = out[ownAt], out[ownAt-1]
		ownAt--
	}
	return out
}

// deploy installs a group of methods, the first one when none is given, and carries
// on with the next when it does not start.
func (s *LinkService) deploy(ctx context.Context, e *linkEnds, group []string) error {
	all := groups(e.link)
	if group != nil {
		all = [][]string{group}
	}
	if len(all) == 0 {
		return errors.New("there is no method to use")
	}
	spec := s.spec(e)
	ports, skipped := s.portsOf(e)
	if len(ports) == 0 && !spec.Egress {
		return errors.New("there is nothing to forward yet: make a config or add a port first")
	}
	spec.Ports = ports
	var last error
	for _, ids := range all {
		in, out, err := links.Render(spec, ids)
		if err == nil {
			if err = links.Prepare(ctx, e.in, e.inF, in.Needs); err == nil {
				err = links.Prepare(ctx, e.out, e.outF, out.Needs)
			}
		}
		if err == nil {
			err = links.ApplyBoth(ctx, e.in, e.out, spec.ID, in, out)
		}
		if err != nil {
			last = fmt.Errorf("%s: %w", ids[0], err)
			logger.Warning("tunnel ", e.link.Name, ": ", last)
			continue
		}
		e.link.Running, e.link.Enable = asJSON(ids), true
		linkRun.Lock()
		linkRun.states[e.link.Id] = &LinkState{Method: ids[0], Carried: portNumbers(ports), Skipped: skipped, At: time.Now().UnixMilli()}
		linkRun.Unlock()
		forgetLinkHosts()
		err = database.GetDB().Model(&model.Link{}).Where("id = ?", e.link.Id).Updates(map[string]any{"running": e.link.Running, "enable": true}).Error
		wayOutChanged()
		return err
	}
	return last
}

func portNumbers(ports []shahab.Port) []int {
	out := make([]int, 0, len(ports))
	for _, p := range ports {
		out = append(out, p.Port)
	}
	sort.Ints(out)
	return out
}

// portsOf is what the link forwards: the operator's own ports and, when asked for,
// every config of this panel that users can reach on the Iran server.
func (s *LinkService) portsOf(e *linkEnds) ([]shahab.Port, []SkippedPort) {
	ports := list[shahab.Port](e.link.Ports)
	skipped := []SkippedPort{}
	if !e.link.AllInbounds || e.entry.Local {
		return ports, skipped
	}
	have := map[int]bool{}
	for _, p := range ports {
		have[p.Port] = true
	}
	open, _ := parsePortSet(e.entry.UserPorts)
	// What this link forwards already is taken on the Iran server by the link itself.
	mine := map[int]bool{}
	if st := s.State(e.link.Id); st != nil {
		for _, p := range st.Carried {
			mine[p] = true
		}
	}
	running := len(list[string](e.link.Running)) > 0
	add := func(name string, port int, target string) {
		if port < 1 || have[port] || port >= e.link.Base && port < e.link.Base+links.BasePorts {
			return
		}
		switch {
		case len(open) > 0 && !open.has(port):
			skipped = append(skipped, SkippedPort{port, name, "closed"})
			return
		case !mine[port] && !running && (slices.Contains(e.inF.TCP, port) || slices.Contains(e.inF.UDP, port)),
			port == e.entry.Port && !e.entry.Local:
			skipped = append(skipped, SkippedPort{port, name, "taken"})
			return
		}
		have[port] = true
		ports = append(ports, shahab.Port{Port: port, Target: target, TCP: true, UDP: true})
	}
	rows, err := s.inbounds.GetAllInbounds()
	if err != nil {
		logger.Warning("reading the configs for the tunnel: ", err)
	}
	for _, in := range rows {
		if !in.Enable {
			continue
		}
		host := "127.0.0.1"
		if ip := net.ParseIP(in.Listen); ip != nil && !ip.IsUnspecified() {
			if ip.IsLoopback() {
				continue // private on purpose
			}
			host = in.Listen
		}
		add(in.Remark, in.Port, net.JoinHostPort(host, strconv.Itoa(in.Port)))
	}
	if on, _ := s.settings.GetSubEnable(); on {
		if port, err := s.settings.GetSubPort(); err == nil {
			add("subscription", port, fmt.Sprintf("127.0.0.1:%d", port))
		}
	}
	return ports, skipped
}

// Stop takes a link off its servers but keeps it in the list.
func (s *LinkService) Stop(id int) error {
	return s.start(id, func(ctx context.Context, step func(string, int, int)) error {
		step("remove", 0, 0)
		if err := s.takeDown(ctx, id, false); err != nil {
			return err
		}
		return nil
	})
}

func (s *LinkService) takeDown(ctx context.Context, id int, force bool) error {
	l, err := s.link(id)
	if err != nil {
		return err
	}
	var errs []error
	for _, sid := range []int{l.EntryId, l.ExitId} {
		r, _, err := s.connect(ctx, sid)
		if err == nil {
			err = links.Remove(ctx, r, id)
		}
		errs = append(errs, err)
	}
	err = errors.Join(errs...)
	if err == nil || force {
		linkRun.Lock()
		delete(linkRun.states, id)
		linkRun.Unlock()
		if dberr := database.GetDB().Model(&model.Link{}).Where("id = ?", id).Updates(map[string]any{"running": "[]", "enable": false}).Error; dberr != nil {
			return dberr
		}
		forgetLinkHosts()
		wayOutChanged()
	}
	return err
}

// DeleteLink removes a link everywhere. force forgets it even when a server cannot be
// reached to clean it up.
func (s *LinkService) DeleteLink(ctx context.Context, id int, force bool) error {
	linkRun.Lock()
	if j := linkRun.jobs[id]; j != nil && j.Running {
		linkRun.Unlock()
		return errors.New("something is still running for this tunnel; wait for it to finish")
	}
	lock := linkLock(id)
	linkRun.Unlock()
	lock.Lock()
	defer lock.Unlock()
	if err := s.takeDown(ctx, id, force); err != nil && !force {
		return fmt.Errorf("it could not be taken off the servers, so it was kept: %w", err)
	}
	linkRun.Lock()
	delete(linkRun.jobs, id)
	linkRun.Unlock()
	return database.GetDB().Delete(&model.Link{}, id).Error
}

// ---- watching -------------------------------------------------------------

// Watch looks at every running link, gives it the configs made since, and moves one
// that stays down to its next method. It is called on a timer.
func (s *LinkService) Watch() {
	rows, err := s.Links()
	if err != nil {
		return
	}
	var wg sync.WaitGroup
	for i := range rows {
		l := rows[i]
		if !l.Enable {
			continue
		}
		linkRun.Lock()
		lock := linkLock(l.Id)
		linkRun.Unlock()
		if !lock.TryLock() {
			continue // being worked on
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer lock.Unlock()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			s.watchOne(ctx, l.Id)
		}()
	}
	wg.Wait()
}

func (s *LinkService) watchOne(ctx context.Context, id int) {
	prev := s.State(id)
	if prev == nil {
		prev = &LinkState{}
	}
	next := &LinkState{At: time.Now().UnixMilli(), fails: prev.fails}
	defer func() {
		linkRun.Lock()
		linkRun.states[id] = next
		linkRun.Unlock()
		wayOutChanged()
	}()
	e, err := s.ends(ctx, id)
	if err != nil {
		// Not seeing a server is not the same as the tunnel being down.
		*next = *prev
		next.Error, next.At = err.Error(), time.Now().UnixMilli()
		return
	}
	running := list[string](e.link.Running)
	if len(running) == 0 {
		return
	}
	next.Method = running[0]
	ports, skipped := s.portsOf(e)
	next.Carried, next.Skipped = portNumbers(ports), skipped
	if len(ports) > 0 && !slices.Equal(next.Carried, prev.Carried) || prev.Method == "" && e.entry.Local {
		if err := s.deploy(ctx, e, running); err != nil {
			next.Error = err.Error()
		}
	}
	m, _ := links.MethodByID(running[0])
	if m.Engine == "shahab" {
		st := &shahab.Status{}
		if err := links.Control(ctx, e.in, id, shahab.Request{Cmd: "status"}, st); err != nil {
			next.Error = err.Error()
		} else {
			next.Engine = st
			for _, p := range st.Paths {
				if p.Up && !next.Up {
					next.Up, next.Method = true, p.Name
				}
			}
		}
	} else if len(next.Carried) > 0 {
		next.Up = s.otherEngineUp(ctx, e, m, next.Carried[0])
	} else if e.entry.Local && e.link.AllInbounds {
		next.Up = s.otherEngineUp(ctx, e, m, links.EgressPort(e.link.Base))
	}
	if next.Up {
		next.fails, next.Error = 0, ""
		return
	}
	if next.fails++; next.fails < 3 {
		return
	}
	next.fails = 0
	all := groups(e.link)
	at := slices.IndexFunc(all, func(g []string) bool { return g[0] == running[0] })
	if len(all) < 2 {
		return
	}
	to := all[(at+1)%len(all)]
	logger.Warning("tunnel ", e.link.Name, " is down with ", running[0], ", moving to ", to[0])
	if err := s.deploy(ctx, e, to); err != nil {
		next.Error = err.Error()
	}
	next.Method = to[0]
}

func (s *LinkService) otherEngineUp(ctx context.Context, e *linkEnds, m links.Method, port int) bool {
	if m.Engine == "gre" {
		_, err := e.in.Run(ctx, "ping -c 2 -W 2 -q "+s.spec(e).ExitInner(m.Carrier)+" >/dev/null")
		return err == nil
	}
	// The FRP server opens the users' port only while its other end is connected.
	out, err := e.in.Run(ctx, fmt.Sprintf("ss -ltnuH 'sport = :%d'", port))
	return err == nil && strings.TrimSpace(out) != ""
}

// ---- addresses in the configs ---------------------------------------------

func forgetLinkHosts() {
	linkRun.Lock()
	linkRun.hosts = nil
	linkRun.Unlock()
}

// LinkShareHost is the Iran address users reach a port of this panel at, or "" when
// no running tunnel carries it. Every generated config and the subscription link ask
// here, so nobody has to type an address anywhere.
func LinkShareHost(port int) string {
	linkRun.Lock()
	defer linkRun.Unlock()
	if linkRun.hosts == nil || time.Since(linkRun.hostsAt) > 20*time.Second {
		linkRun.hosts, linkRun.hostsAt = loadLinkHosts(), time.Now()
	}
	return linkRun.hosts[port]
}

// loadLinkHosts needs linkRun held.
func loadLinkHosts() map[int]string {
	out := map[int]string{}
	db := database.GetDB()
	if db == nil {
		return out
	}
	var rows []model.Link
	if err := db.Where("enable = ?", true).Order("id").Find(&rows).Error; err != nil {
		return out
	}
	for _, l := range rows {
		var entry, exit model.LinkServer
		if db.First(&entry, l.EntryId).Error != nil || db.First(&exit, l.ExitId).Error != nil || !exit.Local {
			continue
		}
		host := entry.Public
		if host == "" {
			host = entry.Host
		}
		if host == "" {
			continue
		}
		add := func(p int) {
			if out[p] == "" {
				out[p] = host
			}
		}
		// A port the operator sends to a service here under another number is not the
		// config's own port, so only the same number counts.
		for _, p := range list[shahab.Port](l.Ports) {
			if _, target, err := net.SplitHostPort(p.Target); err == nil && target == strconv.Itoa(p.Port) {
				add(p.Port)
			}
		}
		if !l.AllInbounds {
			continue
		}
		if st := linkRun.states[l.Id]; st != nil && len(st.Carried) > 0 {
			for _, p := range st.Carried {
				add(p)
			}
			continue
		}
		// Right after a start, or while a server does not answer, nothing has been
		// looked at yet.
		open, _ := parsePortSet(entry.UserPorts)
		var ports []int
		db.Model(&model.Inbound{}).Where("enable = ?", true).Pluck("port", &ports)
		if sub, err := (&SettingService{}).GetSubPort(); err == nil {
			ports = append(ports, sub)
		}
		for _, p := range ports {
			if len(open) == 0 || open.has(p) {
				add(p)
			}
		}
	}
	// The panel's own server, when its address was written down: customers reach whatever
	// no tunnel carries there.
	var here model.LinkServer
	if db.Where("local = ? AND public <> ''", true).Limit(1).Find(&here).RowsAffected == 1 {
		var ports []int
		db.Model(&model.Inbound{}).Pluck("port", &ports)
		if sub, err := (&SettingService{}).GetSubPort(); err == nil {
			ports = append(ports, sub)
		}
		for _, p := range ports {
			if out[p] == "" {
				out[p] = here.Public
			}
		}
	}
	return out
}

func init() {
	SubShareHost = func() (string, int) {
		port, err := (&SettingService{}).GetSubPort()
		if err != nil {
			return "", 0
		}
		return LinkShareHost(port), 0
	}
}

// ---- port lists -----------------------------------------------------------

// OpenPorts are the ports of this server that can be reached from outside, or "" when all
// can or nothing is known.
func OpenPorts() string {
	var here model.LinkServer
	db := database.GetDB()
	if db == nil || db.Where("local = ? AND role = ?", true, "iran").Limit(1).Find(&here).RowsAffected == 0 {
		return ""
	}
	return here.UserPorts
}

type portSet [][2]int

func (p portSet) has(port int) bool {
	return slices.ContainsFunc(p, func(r [2]int) bool { return port >= r[0] && port <= r[1] })
}

// parsePortSet reads "2053, 2083, 20000-20100".
func parsePortSet(s string) (portSet, error) {
	var out portSet
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\u060c' }) {
		lo, hi, isRange := strings.Cut(part, "-")
		a, err1 := strconv.Atoi(strings.TrimSpace(lo))
		b, err2 := a, error(nil)
		if isRange {
			b, err2 = strconv.Atoi(strings.TrimSpace(hi))
		}
		if err1 != nil || err2 != nil || a < 1 || b > 65535 || a > b {
			return nil, common.NewErrorf("%q is not a port or a range of ports", part)
		}
		out = append(out, [2]int{a, b})
	}
	return out, nil
}
