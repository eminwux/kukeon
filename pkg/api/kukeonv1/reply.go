// Copyright 2025 Emiliano Spinella (eminwux)
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//
// SPDX-License-Identifier: Apache-2.0

package kukeonv1

import "context"

// Reply is the envelope of every RPC whose payload is one value: the value
// and the structured error, encoded as {"Result": …, "Err": …}. The named
// XxxReply types are aliases of an instance of it, so their wire shape is
// the one the hand-written per-method structs had.
//
// The few replies that carry their payload under another field name
// (ListRealmsReply.Realms, PingReply.Version, …) stay structs: renaming
// those fields would change the wire.
type Reply[T any] struct {
	Result T
	Err    *APIError
}

// callResult performs one RPC whose reply is a Reply[T] and returns its
// Result, with its Err as a Go error. On an APIError the Result is returned
// too, because some handlers report what they did before failing.
func callResult[T any](ctx context.Context, c *UnixClient, method string, args any) (T, error) {
	return callReply(ctx, c, method, args, func(r *Reply[T]) (T, *APIError) { return r.Result, r.Err })
}

// callReply performs one RPC into a new R and returns the payload and the
// APIError that payload selects from it, the error mapped back to its
// sentinel by FromAPIError. A transport error returns the zero payload: the
// reply was never decoded, and the abandoned call may still write it.
func callReply[R, T any](
	ctx context.Context, c *UnixClient, method string, args any, payload func(*R) (T, *APIError),
) (T, error) {
	reply := new(R)
	if err := c.call(ctx, method, args, reply); err != nil {
		var zero T
		return zero, err
	}
	v, apiErr := payload(reply)
	return v, FromAPIError(apiErr)
}
