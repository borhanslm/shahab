package model

// LinkServer is a machine the panel reaches over SSH to run tunnels on.
type LinkServer struct {
	Id   int    `json:"id" gorm:"primaryKey;autoIncrement"`
	Name string `json:"name" gorm:"not null;default:''"`
	// Role is "iran" or "foreign".
	Role string `json:"role" gorm:"not null;default:'foreign'"`
	// Local is the machine the panel runs on; it needs no SSH.
	Local bool   `json:"local" gorm:"default:false"`
	Host  string `json:"host" gorm:"default:''"`
	Port  int    `json:"port" gorm:"default:22"`
	User  string `json:"user" gorm:"column:ssh_user;default:'root'"`
	// Secret is a private key or a password of the operator's, sealed. Empty means
	// the panel's own key.
	Secret string `json:"-" gorm:"default:''"`
	// HasSecret tells the page which of the two it is.
	HasSecret bool   `json:"hasSecret" gorm:"-"`
	HostKey   string `json:"-" gorm:"default:''"`
	// Public is the address users and the other servers reach it at, when that is not
	// Host: a server behind a router, for example.
	Public string `json:"public" gorm:"default:''"`
	// UserPorts are the ports that reach this server from outside, as "2053,2083" or
	// "20000-20100". Empty means all of them.
	UserPorts string `json:"userPorts" gorm:"default:''"`
	Facts     string `json:"facts" gorm:"default:''"`
	Error     string `json:"error" gorm:"default:''"`
	SeenAt    int64  `json:"seenAt" gorm:"default:0"`
	CreatedAt int64  `json:"createdAt" gorm:"default:0"`
}

// TableName pins the table name.
func (LinkServer) TableName() string { return "link_servers" }

// Link is a tunnel between an Iran server and a foreign one. With the panel abroad,
// users reach the Iran server and the services are on the foreign one. With the panel in
// Iran, the services are there and what users open leaves from the foreign server.
type Link struct {
	Id      int    `json:"id" gorm:"primaryKey;autoIncrement"`
	Name    string `json:"name" gorm:"not null;default:''"`
	EntryId int    `json:"entryId" gorm:"index;default:0"`
	ExitId  int    `json:"exitId" gorm:"index;default:0"`
	Enable  bool   `json:"enable"`
	// Auto picks the methods from the speed test; otherwise Methods is the
	// operator's own order.
	Auto bool `json:"auto"`
	// Encrypted leaves out the methods that do not hide what they carry.
	Encrypted bool `json:"encrypted"`
	// Balance spreads users over all the working methods of the running engine.
	Balance bool `json:"balance"`
	// AllInbounds is for everybody on this panel, now and later: their configs are
	// forwarded to it, or with the panel in Iran, what they open goes out through it.
	AllInbounds bool `json:"allInbounds"`
	// IranDirect lets sites inside Iran be reached from the Iran server itself. Only
	// with the panel in Iran.
	IranDirect bool `json:"iranDirect"`
	// Methods is the order of preference, a JSON list.
	Methods string `json:"methods" gorm:"default:'[]'"`
	// Running is the part of Methods that is installed now, a JSON list.
	Running string `json:"running" gorm:"default:'[]'"`
	// Ports the operator added by hand, a JSON list of shahab.Port.
	Ports string `json:"ports" gorm:"default:'[]'"`
	// Base is the first of three ports the tunnel itself uses between the servers.
	Base    int    `json:"base" gorm:"default:55500"`
	SNI     string `json:"sni" gorm:"default:''"`
	Token   string `json:"-" gorm:"default:''"` // sealed
	Results string `json:"results" gorm:"default:'{}'"`
	Error   string `json:"error" gorm:"default:''"`
	// TestedAt and ChangedAt are milliseconds.
	TestedAt  int64 `json:"testedAt" gorm:"default:0"`
	ChangedAt int64 `json:"changedAt" gorm:"default:0"`
	CreatedAt int64 `json:"createdAt" gorm:"default:0"`
}

// TableName pins the table name.
func (Link) TableName() string { return "links" }
