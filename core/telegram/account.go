package telegram

import (
	"context"
	"fmt"

	"github.com/c1r5/tg-monitor/core/model"
	"github.com/gotd/td/tg"
)

// Account returns the account bound to the active session.
// TelegramClient satisfies contracts.SessionReader.
func (c *TelegramClient) Account(ctx context.Context) (model.Account, error) {
	var account model.Account
	err := c.withAPI(ctx, func(ctx context.Context, api *tg.Client) error {
		users, err := api.UsersGetUsers(ctx, []tg.InputUserClass{&tg.InputUserSelf{}})
		if err != nil {
			return err
		}
		for _, u := range users {
			user, ok := u.(*tg.User)
			if !ok {
				continue
			}
			account.ID = user.ID
			account.Username, _ = user.GetUsername()
			account.FirstName, _ = user.GetFirstName()
			account.LastName, _ = user.GetLastName()
			account.Phone, _ = user.GetPhone()
			account.Bot = user.Bot
			return nil
		}
		return fmt.Errorf("conta ausente")
	})
	return account, err
}
