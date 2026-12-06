package module

import (
	"fmt"

	"github.com/c1r5/tg-monitor/core/contracts"
)

// ModuleOptions holds dependencies a module may receive.
// A nil field means the module does not use that dependency.
// A module that requires it fails at construction.
type ModuleOptions struct {
	Session    contracts.SessionReader
	Store      contracts.ChatStore
	Dialogs    contracts.DialogSource
	Joiner     contracts.Joiner
	History    contracts.HistorySource
	Publisher  contracts.Publisher
	WithImages bool
	Images     contracts.ImageRegistry
}

type Field string

const (
	FieldSession   Field = "session"
	FieldStore     Field = "store"
	FieldDialogs   Field = "dialogs"
	FieldJoiner    Field = "joiner"
	FieldHistory   Field = "history"
	FieldPublisher Field = "publisher"
	FieldImages    Field = "images"
)

// Require returns an error naming the first missing required field.
func (o ModuleOptions) Require(fields ...Field) error {
	for _, field := range fields {
		var missing bool
		switch field {
		case FieldSession:
			missing = o.Session == nil
		case FieldStore:
			missing = o.Store == nil
		case FieldDialogs:
			missing = o.Dialogs == nil
		case FieldJoiner:
			missing = o.Joiner == nil
		case FieldHistory:
			missing = o.History == nil
		case FieldPublisher:
			missing = o.Publisher == nil
		case FieldImages:
			// The registry is only a dependency when the module was asked to publish images.
			missing = o.WithImages && o.Images == nil
		default:
			return fmt.Errorf("campo %s desconhecido", field)
		}
		if missing {
			return fmt.Errorf("módulo sem %s", field)
		}
	}
	return nil
}
