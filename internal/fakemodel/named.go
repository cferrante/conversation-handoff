package fakemodel

import (
	"fmt"
	"net/http"
	"strings"
)

// Named is a fake API with three models, for trying the programs by hand or from a script. Each
// behaves as its name says, and any other name isn't there:
//
//   - fake-model answers when the store opens, and hands off everything else
//   - fake-handoff hands off everything
//   - fake-invents answers everything, even what no fact says
func Named() *Server {
	return &Server{Respond: func(_ int, a Asked) Response {
		hours := Answer("We open Monday to Friday, 9 am to 6 pm.", "hours")
		asksHours := strings.Contains(strings.ToLower(a.Customer), "hours")
		switch {
		case a.Model == "fake-handoff", a.Model == "fake-model" && !asksHours:
			return Response{Text: Handoff("")}
		case a.Model == "fake-model", a.Model == "fake-invents" && asksHours:
			return Response{Text: hours}
		case a.Model == "fake-invents":
			return Response{Text: Answer("Yes, we do!", "hours")}
		}
		return Response{Status: http.StatusNotFound, Text: fmt.Sprintf("model '%s' not found", a.Model)}
	}}
}
