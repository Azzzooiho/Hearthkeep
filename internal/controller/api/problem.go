// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/say"
	"github.com/azzzooiho/hearthkeep/internal/trouble"
)

// Problem is an RFC 9457 error with a code for its text, so the web page can
// show it in the reader's language. Detail is always plain English.
type Problem struct {
	huma.ErrorModel
	Code   string   `json:"code,omitempty" doc:"Identifies the text in detail, for translation"`
	Values []string `json:"values,omitempty" doc:"The values in the text, in order"`
}

func init() {
	huma.NewError = func(status int, msg string, errs ...error) huma.StatusError {
		return newProblem(status, say.Code(msg), nil, msg, errs...)
	}
}

func newProblem(status int, code string, values []string, msg string, errs ...error) *Problem {
	p := &Problem{Code: code, Values: values}
	p.Status = status
	p.Title = http.StatusText(status)
	p.Detail = msg
	for _, err := range errs {
		if err != nil {
			p.Add(err)
		}
	}
	return p
}

// problem turns an error into a response with its own text.
func problem(status int, err error, details ...error) error {
	if p := trouble.Words(err); p != nil {
		err = p
	}
	if e, ok := say.Find(err); ok {
		return newProblem(status, e.Code, e.Values, plain(err), details...)
	}
	return newProblem(status, "", nil, plain(err), details...)
}
