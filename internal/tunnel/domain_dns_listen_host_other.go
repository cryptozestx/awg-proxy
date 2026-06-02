//go:build !darwin

package tunnel

import "context"

func prepareDomainDNSListenHost(ctx context.Context, _ string, _ *CleanupStack) error {
	return ctx.Err()
}
