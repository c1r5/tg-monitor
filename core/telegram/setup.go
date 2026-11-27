package telegram

import gotd "github.com/gotd/td/telegram"

// Setup receives the app credentials from the bolt session before connecting.
// Tests can point the resolver at a local cluster.
type Setup = func(appID int, appHash string, opts *gotd.Options)
