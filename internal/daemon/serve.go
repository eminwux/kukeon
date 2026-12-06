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

package daemon

import (
	"context"

	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

// serve runs the body every single-argument handler shares: it calls fn with
// the service's context and arg, stores the result and the structured error
// in reply, and logs a failure at debug. It returns nil, like every handler:
// net/rpc's own error is for transport failures, and the errdefs sentinels
// survive the wire only inside the reply.
func serve[A, R any](
	s *KukeonV1Service, name string, reply *kukeonv1.Reply[R], fn func(context.Context, A) (R, error), arg A,
) error {
	result, err := fn(s.ctx, arg)
	reply.Result = result
	reply.Err = s.apiError(name, err)
	return nil
}

// serve2 is serve for a method that takes two arguments.
func serve2[A, B, R any](
	s *KukeonV1Service, name string, reply *kukeonv1.Reply[R], fn func(context.Context, A, B) (R, error), a A, b B,
) error {
	return serve(s, name, reply, func(ctx context.Context, a A) (R, error) { return fn(ctx, a, b) }, a)
}

// serve0 is serve for a method that takes no argument.
func serve0[R any](
	s *KukeonV1Service, name string, reply *kukeonv1.Reply[R], fn func(context.Context) (R, error),
) error {
	return serve(s, name, reply, func(ctx context.Context, _ struct{}) (R, error) { return fn(ctx) }, struct{}{})
}

// apiError converts err for the wire, logging it at debug under the method's
// name.
func (s *KukeonV1Service) apiError(name string, err error) *kukeonv1.APIError {
	if err != nil {
		s.logger.DebugContext(s.ctx, name+" returned error", "error", err)
	}
	return kukeonv1.ToAPIError(err)
}

// apiResult pairs a result with its error converted for the wire, for the
// replies whose payload field is not Result and for the handlers that do not
// log.
func apiResult[T any](v T, err error) (T, *kukeonv1.APIError) {
	return v, kukeonv1.ToAPIError(err)
}
