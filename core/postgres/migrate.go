package postgres

import (
	"github.com/c1r5/dbamig"
	"gorm.io/gorm"
)

const schemaVersion = 1

var migrations = dbamig.NewRegistry()

func init() {
	migrations.Register(dbamig.Migration{
		Version:     schemaVersion,
		Description: "Cria a tabela chats",
		Up:          upChats,
		Down:        downChats,
	})
}

func upChats(tx *gorm.DB) error {
	m := tx.Migrator()
	if !m.HasTable(&chatRow{}) {
		return m.CreateTable(&chatRow{})
	}
	stmt := &gorm.Statement{DB: tx}
	if err := stmt.Parse(&chatRow{}); err != nil {
		return err
	}
	for _, idx := range stmt.Schema.ParseIndexes() {
		if m.HasIndex(&chatRow{}, idx.Name) {
			continue
		}
		if err := m.CreateIndex(&chatRow{}, idx.Name); err != nil {
			return err
		}
	}
	return nil
}

func downChats(tx *gorm.DB) error {
	return tx.Migrator().DropTable(&chatRow{})
}
