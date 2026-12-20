// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"encoding/json"
)

// SpecJSON returns the OpenAPI document as indented JSON. It builds the API
// without dependencies; handlers are registered but never called.
func SpecJSON() ([]byte, error) {
	_, a := New(Deps{})
	b, err := json.MarshalIndent(a.OpenAPI(), "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}
