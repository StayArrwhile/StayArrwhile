// Package emby is the Emby connector's interface stub. Emby is optional
// (PRODUCT.md): the connection card, library mapping and refresh-on-import
// are shared with Jellyfin and Plex, but the connector itself arrives
// later. Every call answers ErrNotBuilt, in plain words.
package emby

import (
	"context"
	"errors"
)

// ErrNotBuilt is returned by every call until the connector is written.
var ErrNotBuilt = errors.New("the Emby connector isn't built yet; connect Jellyfin or Plex for now")

// Client is the stub.
type Client struct {
	BaseURL string
	Token   string
}

// Info would return the server's name, version and id.
func (c *Client) Info(context.Context) (name, version, id string, err error) {
	return "", "", "", ErrNotBuilt
}

// Refresh would rescan the folders.
func (c *Client) Refresh(context.Context, ...string) error { return ErrNotBuilt }
