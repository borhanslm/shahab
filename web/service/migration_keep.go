package service

import (
	"io"
	"os"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	glog "gorm.io/gorm/logger"

	"github.com/mhsanaei/3x-ui/v2/database"
	"github.com/mhsanaei/3x-ui/v2/database/model"
	"github.com/mhsanaei/3x-ui/v2/util/common"
)

// keptRows are what a restored backup must not take away from a running panel: who
// signs in to it, and the servers and tunnels it runs.
type keptRows struct {
	admins  []model.User
	servers []model.LinkServer
	links   []model.Link
	shop    []model.StoreSite
	orders  []model.StoreOrder
	people  []model.StoreCustomer
	owned   []model.StoreOwned
	sms     []model.StoreSms
}

func keepRows() *keptRows {
	k, db := &keptRows{}, database.GetDB()
	db.Where("is_super_admin = ?", true).Find(&k.admins)
	db.Find(&k.servers)
	db.Find(&k.links)
	db.Find(&k.shop)
	db.Find(&k.orders)
	db.Find(&k.people)
	db.Find(&k.owned)
	db.Find(&k.sms)
	return k
}

// putBack restores them over the backup. A name the backup has too becomes this
// panel's login; the backup's other admins stay as they came.
func (k *keptRows) putBack() error {
	if k == nil {
		return nil
	}
	return database.GetDB().Transaction(func(tx *gorm.DB) error {
		for _, u := range k.admins {
			var there model.User
			err := tx.Where("username = ?", u.Username).First(&there).Error
			if err != nil && !database.IsNotFound(err) {
				return err
			}
			u.Id = there.Id // 0 makes a new row
			if err := tx.Save(&u).Error; err != nil {
				return err
			}
		}
		// A backup of this panel brings its own shop; one from elsewhere has none.
		var shops int64
		if err := tx.Model(&model.StoreSite{}).Count(&shops).Error; err != nil {
			return err
		}
		if shops == 0 && len(k.shop) > 0 {
			if err := tx.Create(&k.shop).Error; err != nil {
				return err
			}
			for _, rows := range []struct {
				n    int
				list any
			}{{len(k.orders), &k.orders}, {len(k.people), &k.people}, {len(k.owned), &k.owned}, {len(k.sms), &k.sms}} {
				if rows.n > 0 {
					if err := tx.Create(rows.list).Error; err != nil {
						return err
					}
				}
			}
		}
		if len(k.servers) == 0 {
			return nil
		}
		for _, table := range []any{&model.Link{}, &model.LinkServer{}} {
			if err := tx.Where("1 = 1").Delete(table).Error; err != nil {
				return err
			}
		}
		if err := tx.Create(&k.servers).Error; err != nil {
			return err
		}
		if len(k.links) > 0 {
			return tx.Create(&k.links).Error
		}
		return nil
	})
}

// BackupPreview is what a backup holds, for the question before it is restored.
type BackupPreview struct {
	Inbounds int64    `json:"inbounds"`
	Clients  int64    `json:"clients"`
	Names    []string `json:"names"`
}

// PreviewBackup looks into a backup without touching anything.
func (s *ServerService) PreviewBackup(src dbFile) (*BackupPreview, error) {
	if valid, err := database.IsSQLiteDB(src); err != nil || !valid {
		return nil, common.NewError("this is not a panel backup (.db)")
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp("", "backup-*.db")
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = os.Remove(tmp.Name())
		database.RemoveSidecars(tmp.Name())
	}()
	_, err = io.Copy(tmp, src)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	if err := database.ValidateSQLiteDB(tmp.Name()); err != nil {
		return nil, common.NewErrorf("the backup is damaged: %v", err)
	}
	db, err := gorm.Open(sqlite.Open(tmp.Name()+"?mode=ro"), &gorm.Config{Logger: glog.Discard})
	if err != nil {
		return nil, err
	}
	defer func() {
		if raw, err := db.DB(); err == nil {
			raw.Close()
		}
	}()
	p := &BackupPreview{Names: []string{}}
	if err := db.Table("inbounds").Count(&p.Inbounds).Error; err != nil {
		return nil, common.NewError("this file is a database, but not one of a panel like this")
	}
	db.Table("client_traffics").Count(&p.Clients)
	db.Table("inbounds").Order("id").Limit(12).Pluck("remark", &p.Names)
	return p, nil
}
