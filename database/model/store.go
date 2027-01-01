package model

// StoreSite is the shop website customers see. There is one row; what it looks like
// and says is one JSON document (service.StoreConfig).
type StoreSite struct {
	Id     int    `json:"id" gorm:"primaryKey"`
	Enable bool   `json:"enable"`
	Data   string `json:"data" gorm:"type:text"`
}

// TableName pins the table name.
func (StoreSite) TableName() string { return "store_sites" }

// The states an order goes through.
const (
	OrderNew        = "new"        // placed, nothing paid yet
	OrderPending    = "pending"    // the customer says it is paid; waiting for the seller
	OrderDelivering = "delivering" // approved, the account is being made
	OrderDone       = "done"
	OrderRejected   = "rejected"
)

// StoreOrder is one order from the shop website. What was bought is copied from the
// plan, so changing a plan later does not change what somebody already paid for.
type StoreOrder struct {
	Id         int    `json:"id" gorm:"primaryKey;autoIncrement"`
	Code       string `json:"code" gorm:"uniqueIndex"` // the customer's key to the order
	CustomerId int    `json:"customerId" gorm:"index;default:0"`
	PlanId     int    `json:"planId"`
	PlanName   string `json:"planName"`
	TotalGb    int64  `json:"totalGb"` // bytes, 0 = unlimited
	Days       int    `json:"days"`
	LimitIp    int    `json:"limitIp"`
	InboundIds string `json:"inboundIds"`
	Price      int64  `json:"price"`
	Name       string `json:"name"`
	Contact    string `json:"contact"`
	Note       string `json:"note" gorm:"type:text"`
	PayRef     string `json:"payRef"`
	Receipt    string `json:"receipt"` // file name in the receipts folder
	Uploads    int    `json:"-"`
	Renew      bool   `json:"renew"` // adds to an account that exists
	Status     string `json:"status" gorm:"index"`
	Reason     string `json:"reason"`
	Email      string `json:"email" gorm:"index"`
	SubId      string `json:"subId"`
	CreatedAt  int64  `json:"createdAt" gorm:"autoCreateTime:milli"`
	PaidAt     int64  `json:"paidAt"`
	DecidedAt  int64  `json:"decidedAt"`
}

// TableName pins the table name.
func (StoreOrder) TableName() string { return "store_orders" }

// StoreCustomer is somebody who signed up on the shop website with their mobile number.
type StoreCustomer struct {
	Id        int    `json:"id" gorm:"primaryKey;autoIncrement"`
	Phone     string `json:"phone" gorm:"uniqueIndex"` // 09xxxxxxxxx
	Name      string `json:"name"`
	Blocked   bool   `json:"blocked"`
	CreatedAt int64  `json:"createdAt" gorm:"autoCreateTime:milli"`
	SeenAt    int64  `json:"seenAt"`
}

// TableName pins the table name.
func (StoreCustomer) TableName() string { return "store_customers" }

// StoreSession is one signed-in browser. Only the hash of its secret is kept.
type StoreSession struct {
	Id         int    `json:"id" gorm:"primaryKey;autoIncrement"`
	CustomerId int    `json:"customerId" gorm:"index"`
	Hash       string `json:"-" gorm:"uniqueIndex"`
	SeenAt     int64  `json:"seenAt"`
}

// TableName pins the table name.
func (StoreSession) TableName() string { return "store_sessions" }

// StoreOwned is an account a customer added to their page themselves, by its link.
type StoreOwned struct {
	Id         int    `json:"id" gorm:"primaryKey;autoIncrement"`
	CustomerId int    `json:"customerId" gorm:"uniqueIndex:idx_store_owned,priority:1"`
	Email      string `json:"email" gorm:"uniqueIndex:idx_store_owned,priority:2"`
}

// TableName pins the table name.
func (StoreOwned) TableName() string { return "store_owned" }

// StoreSms is how the shop sends text messages. There is one row; the secrets are sealed.
type StoreSms struct {
	Id       int    `json:"id" gorm:"primaryKey"`
	Mode     string `json:"mode"` // otp, shared, base or line; see service/sms.go
	ApiKey   string `json:"-"`
	Username string `json:"username"`
	Password string `json:"-"`
	BodyId   int    `json:"bodyId"`  // the approved text the code goes into
	ReadyId  int    `json:"readyId"` // the one that says an order is ready; 0 sends none
	Sender   string `json:"sender"`  // the seller's own line
}

// TableName pins the table name.
func (StoreSms) TableName() string { return "store_sms" }
