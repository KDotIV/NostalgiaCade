package pilot

import (
	"context"
	"github.com/KdotIV/NostalgiaCade/internal/catalogclient"
)

// APIResolver keeps catalog credentials in the operator process.
func APIResolver(baseURL, token string) func(context.Context, string) (string, error) {
	return catalogclient.APIResolver(baseURL, token)
}
