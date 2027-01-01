package service

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v2/database"
	"github.com/mhsanaei/3x-ui/v2/database/model"
	"github.com/mhsanaei/3x-ui/v2/logger"
)

// Turning a sale into a working account, for the Telegram shop and the website alike.

// sale is what a buyer is to hold.
type sale struct {
	Email    string
	SubId    string // for a new account; one that exists keeps its own
	TotalGb  int64  // bytes, 0 = unlimited
	Days     int
	LimitIp  int
	Inbounds []int // none means all of them
	TgId     int64
	Comment  string
	FromNow  bool // count the days from now, not from the first connection
}

// AccountsChanged, when set, makes the running services follow a change to the
// accounts of these inbounds. The controllers own that code and set it.
var AccountsChanged func(inboundIds []int)

// selling keeps two sales from working out a renewal of the same account at once.
var selling sync.Mutex

const dayMs = int64(24 * time.Hour / time.Millisecond)

// shopGrant works out what an account holds after buying, from what it holds now.
// Nothing already paid for is lost: days are added to the days left, and traffic to
// the traffic left. Usage counters are never reset, so the quota is expressed on top
// of what was used.
func shopGrant(addBytes int64, days int, now time.Time, total, used, expiry int64) (newTotal, newExpiry int64) {
	nowMs := now.UnixMilli()
	active := expiry <= 0 || expiry > nowMs
	switch {
	case expiry == 0: // never ends, and buying more does not change that
	case expiry < 0: // bought but never used: the days start with the first connection
		newExpiry = expiry - int64(days)*dayMs
	default:
		from := now
		if expiry > nowMs {
			from = time.UnixMilli(expiry)
		}
		newExpiry = from.AddDate(0, 0, days).UnixMilli()
	}
	if addBytes <= 0 {
		return 0, newExpiry
	}
	base := used
	if active && total > used {
		base = total
	}
	return base + addBytes, newExpiry
}

// planInbounds reads which inbounds a plan names; none means all.
func planInbounds(p *model.ShopPlan) []int {
	if ids := parseIDs(p.InboundIds); len(ids) > 0 {
		return ids
	}
	if p.InboundId > 0 {
		return []int{p.InboundId}
	}
	return nil
}

func parseIDs(list string) []int {
	var ids []int
	for _, part := range strings.Split(list, ",") {
		if id, err := strconv.Atoi(strings.TrimSpace(part)); err == nil && id > 0 && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// sellable narrows the wanted inbounds to those that are there, on, and able to hold
// accounts.
func sellable(wanted []int) ([]int, error) {
	all, err := (&AccountService{}).AssignableInboundsFor(&model.User{IsSuperAdmin: true})
	if err != nil {
		return nil, err
	}
	var ids []int
	for _, in := range all {
		if in.Enable && (len(wanted) == 0 || slices.Contains(wanted, in.InboundId)) {
			ids = append(ids, in.InboundId)
		}
	}
	if len(ids) == 0 {
		return nil, errors.New("none of this plan's inbounds is switched on")
	}
	return ids, nil
}

// sell makes the account, or adds to the one that exists. It returns the account's
// subscription id.
func sell(s sale) (string, error) {
	selling.Lock()
	defer selling.Unlock()
	accounts, inbounds := &AccountService{}, &InboundService{}
	old, err := accounts.GetAccountByEmail(s.Email)
	if err != nil {
		return "", err
	}
	entry := map[string]any{"email": s.Email, "enable": true, "subId": s.SubId, "tgId": s.TgId, "comment": s.Comment, "limitIp": s.LimitIp}
	var ids []int
	if old == nil {
		expiry := -int64(s.Days) * dayMs
		if s.FromNow {
			expiry = time.Now().AddDate(0, 0, s.Days).UnixMilli()
		}
		if s.Days <= 0 {
			expiry = 0
		}
		entry["totalGB"], entry["expiryTime"] = s.TotalGb, expiry
		if ids, err = sellable(s.Inbounds); err != nil {
			return "", err
		}
		for _, id := range ids {
			if err := inbounds.AdmitAccount(id, s.Email); err != nil {
				return "", err
			}
		}
	} else {
		// Everything about the account stays except what was bought.
		raw, err := json.Marshal(old)
		if err != nil {
			return "", err
		}
		entry = map[string]any{}
		if err := json.Unmarshal(raw, &entry); err != nil {
			return "", err
		}
		var used int64
		if traffic, _, lookupErr := inbounds.GetClientByEmail(s.Email); lookupErr == nil && traffic != nil {
			used = traffic.Up + traffic.Down
		}
		total, expiry := shopGrant(s.TotalGb, s.Days, time.Now(), old.TotalGB, used, old.ExpiryTime)
		entry["enable"], entry["totalGB"], entry["expiryTime"] = true, total, expiry
		if s.LimitIp > 0 || old.LimitIP > 0 {
			entry["limitIp"] = s.LimitIp
		}
		if old.SubID == "" {
			entry["subId"] = s.SubId
		}
		if ids, err = accounts.InboundIdsForEmail(s.Email); err != nil {
			return "", err
		}
		if len(ids) == 0 {
			if ids, err = sellable(s.Inbounds); err != nil {
				return "", err
			}
		}
	}
	// Through JSON, which is how an entry always reaches this: its numbers are read as
	// JSON's own, and a Go integer there counts as none.
	raw, err := json.Marshal(entry)
	if err != nil {
		return "", err
	}
	entry = map[string]any{}
	if err := json.Unmarshal(raw, &entry); err != nil {
		return "", err
	}
	saved, err := accounts.SaveAccountWithoutInbound(entry)
	if err != nil {
		return "", err
	}
	touched, err := accounts.ApplyMembershipsFrom(s.Email, 0, ids, ids, true)
	if err != nil {
		return "", err
	}
	for _, id := range ids {
		if !slices.Contains(touched, id) {
			touched = append(touched, id)
		}
	}
	if failed := (&NodeService{}).PropagateAccountEditToNodes(s.Email); len(failed) > 0 {
		logger.Warning("a sale did not reach these nodes: ", failed)
	}
	if AccountsChanged != nil {
		AccountsChanged(touched)
	}
	return saved.SubID, nil
}

// accountNow is what a customer sees of their own account.
type accountNow struct {
	Enable bool  `json:"enable"`
	Used   int64 `json:"used"`
	Total  int64 `json:"total"`
	Expiry int64 `json:"expiry"`
	Online int64 `json:"online"`
}

func readAccount(email string) *accountNow {
	acc, err := (&AccountService{}).GetAccountByEmail(email)
	if err != nil || acc == nil {
		return nil
	}
	out := &accountNow{Enable: acc.Enable, Total: acc.TotalGB, Expiry: acc.ExpiryTime}
	var t struct {
		Up, Down, ExpiryTime, LastOnline int64
		Enable                           bool
	}
	if database.GetDB().Table("client_traffics").Where("email = ?", email).Limit(1).Scan(&t).Error == nil {
		out.Used, out.Online = t.Up+t.Down, t.LastOnline
		out.Enable = out.Enable && t.Enable
		if t.ExpiryTime != 0 {
			out.Expiry = t.ExpiryTime
		}
	}
	return out
}

// AccountOfSub is the account behind a subscription id.
func AccountOfSub(subId string) *accountNow {
	if acc := accountBySub(subId); acc != nil {
		return readAccount(acc.Email)
	}
	return nil
}

func accountBySub(subId string) *model.Account {
	var acc model.Account
	if subId == "" || database.GetDB().Where("sub_id = ?", subId).First(&acc).Error != nil {
		return nil
	}
	return &acc
}
