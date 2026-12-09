// SPDX-License-Identifier: Apache-2.0
package main

import "net/http"

func listSessions(w http.ResponseWriter, r *http.Request) {
	s, e := openSessionStore()
	if e != nil {
		reject(w, 409, "session_inventory_unavailable")
		return
	}
	defer s.close()
	rows, e := s.list()
	if e != nil {
		reject(w, 409, "session_inventory_unavailable")
		return
	}
	reply(w, 200, rows)
}
