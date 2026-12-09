package client

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// pollInterval is the delay between resource state polls.
var pollInterval = 5 * time.Second

// maxConsecutiveTransient is how many consecutive retryable errors (429/5xx or
// transport failures) a polling loop tolerates before giving up. One-shot CRUD
// requests are never retried (they may not be idempotent); only read-only
// polling loops absorb transient failures.
const maxConsecutiveTransient = 4

// isRetryablePollError reports whether an error seen while polling should be
// tolerated (a transient server/transport condition) rather than aborting the
// wait. Context cancellation/deadline is never retryable.
func isRetryablePollError(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil {
		return false
	}
	var apiErr *APIError
	if asAPIError(err, &apiErr) {
		return apiErr.StatusCode == http.StatusTooManyRequests || apiErr.StatusCode >= 500
	}
	// Non-API errors from polling are transport-level (connection reset, EOF,
	// per-request timeout, ...) and worth tolerating a few times.
	return true
}

// WaitForInstanceStable polls a VM until it reaches a stable state, a terminal
// failure, or the context deadline. It returns the last observed instance.
//
// It is resilient to transient "not found" immediately after instantiation: the
// new VM may not yet be queryable, so 404s are treated as "keep waiting" until
// the context expires. Transient 429/5xx/transport errors are tolerated up to
// maxConsecutiveTransient consecutive polls.
func (c *Client) WaitForInstanceStable(ctx context.Context, id int) (*Instance, error) {
	var last *Instance
	transient := 0
	for {
		inst, err := c.GetInstance(ctx, id)
		switch {
		case err == nil:
			transient = 0
			last = inst
			if IsTerminalFailure(inst.State.Code()) {
				return inst, fmt.Errorf("instance %d entered terminal state %s while waiting to become ready", id, StateName(inst.State.Code()))
			}
			if name, failed := LCMFailure(inst.State.Code(), inst.LCMState.String()); failed {
				return inst, fmt.Errorf("instance %d entered LCM state %s while waiting to become ready", id, name)
			}
			if IsStableRunning(inst.State.Code(), inst.LCMState.String()) {
				return inst, nil
			}
		case IsNotFound(err):
			transient = 0
			// Not visible yet; keep polling.
		case isRetryablePollError(ctx, err):
			transient++
			if transient >= maxConsecutiveTransient {
				return last, fmt.Errorf("repeated transient errors while waiting for instance %d: %w", id, err)
			}
		default:
			return last, err
		}

		if err := sleep(ctx, pollInterval); err != nil {
			if last != nil {
				return last, fmt.Errorf("timed out waiting for instance %d to become ready (last state %s, lcm_state %q): %w", id, StateName(last.State.Code()), last.LCMState.String(), err)
			}
			return nil, fmt.Errorf("timed out waiting for instance %d to become visible: %w", id, err)
		}
	}
}

// WaitForInstanceState polls until a VM reaches the target state, hits a
// terminal failure or an LCM failure state, or the context deadline is reached.
// Target ACTIVE is reached only at LCM RUNNING (see IsStableRunning).
func (c *Client) WaitForInstanceState(ctx context.Context, id, target int) (*Instance, error) {
	var last *Instance
	transient := 0
	for {
		inst, err := c.GetInstance(ctx, id)
		switch {
		case err == nil:
			transient = 0
			last = inst
			if inst.State.Code() == target && (target != StateActive || IsStableRunning(StateActive, inst.LCMState.String())) {
				return inst, nil
			}
			if IsTerminalFailure(inst.State.Code()) && inst.State.Code() != target {
				return inst, fmt.Errorf("instance %d entered terminal state %s while waiting for %s", id, StateName(inst.State.Code()), StateName(target))
			}
			if name, failed := LCMFailure(inst.State.Code(), inst.LCMState.String()); failed {
				return inst, fmt.Errorf("instance %d entered LCM state %s while waiting for %s", id, name, StateName(target))
			}
		case isRetryablePollError(ctx, err):
			transient++
			if transient >= maxConsecutiveTransient {
				return last, fmt.Errorf("repeated transient errors while waiting for instance %d: %w", id, err)
			}
		default:
			return last, err
		}
		if err := sleep(ctx, pollInterval); err != nil {
			if last != nil {
				return last, fmt.Errorf("timed out waiting for instance %d to reach %s (last state %s, lcm_state %q): %w", id, StateName(target), StateName(last.State.Code()), last.LCMState.String(), err)
			}
			return last, fmt.Errorf("timed out waiting for instance %d to reach %s: %w", id, StateName(target), err)
		}
	}
}

// WaitForInstanceGone polls until a VM is no longer present (404) or reaches the
// DONE state, or the context deadline is reached.
func (c *Client) WaitForInstanceGone(ctx context.Context, id int) error {
	transient := 0
	for {
		inst, err := c.GetInstance(ctx, id)
		switch {
		case IsNotFound(err):
			return nil
		case err == nil:
			transient = 0
			if inst.State.Code() == StateDone {
				return nil
			}
		case isRetryablePollError(ctx, err):
			transient++
			if transient >= maxConsecutiveTransient {
				return fmt.Errorf("repeated transient errors while waiting for instance %d to terminate: %w", id, err)
			}
		default:
			return err
		}

		if err := sleep(ctx, pollInterval); err != nil {
			return fmt.Errorf("timed out waiting for instance %d to terminate: %w", id, err)
		}
	}
}

// waitForGone polls a getter until it returns 404, tolerating transient errors.
// what is used in error messages, e.g. "network 12".
func (c *Client) waitForGone(ctx context.Context, what string, get func(context.Context) error) error {
	transient := 0
	for {
		err := get(ctx)
		switch {
		case IsNotFound(err):
			return nil
		case err == nil:
			transient = 0
		case isRetryablePollError(ctx, err):
			transient++
			if transient >= maxConsecutiveTransient {
				return fmt.Errorf("repeated transient errors while waiting for %s to be deleted: %w", what, err)
			}
		default:
			return err
		}
		if err := sleep(ctx, pollInterval); err != nil {
			return fmt.Errorf("timed out waiting for %s to be deleted: %w", what, err)
		}
	}
}

// WaitForNetworkGone polls until a network no longer exists (404).
func (c *Client) WaitForNetworkGone(ctx context.Context, id int) error {
	return c.waitForGone(ctx, fmt.Sprintf("network %d", id), func(ctx context.Context) error {
		_, err := c.GetNetwork(ctx, id)
		return err
	})
}

// WaitForSecurityGroupGone polls until a security group no longer exists (404).
func (c *Client) WaitForSecurityGroupGone(ctx context.Context, id int) error {
	return c.waitForGone(ctx, fmt.Sprintf("security group %d", id), func(ctx context.Context) error {
		_, err := c.GetSecurityGroup(ctx, id)
		return err
	})
}

// WaitForImageGone polls until an image no longer exists (404).
func (c *Client) WaitForImageGone(ctx context.Context, id int) error {
	return c.waitForGone(ctx, fmt.Sprintf("image %d", id), func(ctx context.Context) error {
		_, err := c.GetImage(ctx, id)
		return err
	})
}

// WaitForImageReady polls an image until it reaches a usable state (READY,
// USED, USED_PERS), fails if it enters ERROR or DELETE, and keeps waiting
// through transitional states (INIT, LOCKED, CLONE, ...). It returns the last
// observed image.
func (c *Client) WaitForImageReady(ctx context.Context, id int) (*Image, error) {
	var last *Image
	transient := 0
	for {
		img, err := c.GetImage(ctx, id)
		switch {
		case err == nil:
			transient = 0
			last = img
			state := NormalizeImageState(img.State.String())
			switch {
			case imageStateReady(state):
				return img, nil
			case imageStateFailed(state):
				return img, fmt.Errorf("image %d entered state %s while waiting to become ready", id, state)
			}
		case IsNotFound(err):
			transient = 0
			// Just created; may not be visible yet.
		case isRetryablePollError(ctx, err):
			transient++
			if transient >= maxConsecutiveTransient {
				return last, fmt.Errorf("repeated transient errors while waiting for image %d: %w", id, err)
			}
		default:
			return last, err
		}
		if err := sleep(ctx, pollInterval); err != nil {
			if last != nil {
				return last, fmt.Errorf("timed out waiting for image %d to become ready (last state %s): %w", id, NormalizeImageState(last.State.String()), err)
			}
			return nil, fmt.Errorf("timed out waiting for image %d to become visible: %w", id, err)
		}
	}
}

// sleep waits for d or until ctx is done, whichever comes first.
func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
