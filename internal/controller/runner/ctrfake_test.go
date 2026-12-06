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

package runner

import (
	"fmt"
	"io"

	containerd "github.com/containerd/containerd/v2/client"
	"github.com/eminwux/kukeon/internal/ctr"
	"github.com/eminwux/kukeon/internal/ctr/ctrtest"
	"github.com/eminwux/kukeon/internal/errdefs"
)

// emptyHost completes f into the containerd most runner tests drive: an
// empty host that accepts every call (f is Lenient), where no container
// exists (GetContainer returns errdefs.ErrContainerNotFound) and ExecTask is
// unexpected. The …Fn fields a test sets on f take precedence.
func emptyHost(f ctrtest.FakeClient) *ctrtest.FakeClient {
	f.Lenient = true
	if f.GetContainerFn == nil {
		f.GetContainerFn = func(string, string) (containerd.Container, error) {
			return nil, errdefs.ErrContainerNotFound
		}
	}
	if f.ExecTaskFn == nil {
		f.ExecTaskFn = func(
			string, string, ctr.ExecSpec, io.Reader, io.Writer, io.Writer,
		) (ctr.ExecProcess, error) {
			return nil, fmt.Errorf("%w: ExecTask", ctrtest.ErrUnexpectedCall)
		}
	}
	return &f
}

// noTaskHost is emptyHost where no container has a task either:
// StopContainer returns errdefs.ErrTaskNotFound unless f sets
// StopContainerFn. The DeleteCell, container-state and reconcile tests use
// it.
func noTaskHost(f ctrtest.FakeClient) *ctrtest.FakeClient {
	if f.StopContainerFn == nil {
		f.StopContainerFn = func(string, string, ctr.StopContainerOptions) (*containerd.ExitStatus, error) {
			return nil, errdefs.ErrTaskNotFound
		}
	}
	return emptyHost(f)
}
