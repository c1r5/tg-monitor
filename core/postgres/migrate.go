package postgres

import (
	"github.com/c1r5/dbamig"
	"gorm.io/gorm"
)

const schemaVersion = 2

var migrations = dbamig.NewRegistry()

func init() {
	migrations.Register(dbamig.Migration{
		Version:     1,
		Description: "Cria a tabela chats",
		Up:          upChats,
		Down:        downChats,
	})
	migrations.Register(dbamig.Migration{
		Version:     2,
		Description: "Cria a tabela images",
		Up:          upImages,
		Down:        downImages,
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

// upImages creates the image registry. It has no foreign key to chats on
// purpose: a chat that turns left keeps its images readable while the messages
// still exist in Telegram.
func upImages(tx *gorm.DB) error {
	m := tx.Migrator()
	if !m.HasTable(&imageRow{}) {
		return m.CreateTable(&imageRow{})
	}
	stmt := &gorm.Statement{DB: tx}
	if err := stmt.Parse(&imageRow{}); err != nil {
		return err
	}
	for _, idx := range stmt.Schema.ParseIndexes() {
		if m.HasIndex(&imageRow{}, idx.Name) {
			continue
		}
		if err := m.CreateIndex(&imageRow{}, idx.Name); err != nil {
			return err
		}
	}
	return nil
}

func downImages(tx *gorm.DB) error {
	return tx.Migrator().DropTable(&imageRow{})
}
