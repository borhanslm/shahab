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
