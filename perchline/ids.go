package perchline

import "strings"

// resourceIDProblem reports the routing problem with an id, if any, phrased for
// the resource the client addressed. A nil error means the id is valid.
//
// The rule is one rule for both resources that are routed on an id: an id must
// be non-empty, may not contain a path separator, and may not be a URL dot
// segment. Every id is routed back on its own item route (/v2/lines/{id},
// /v2/operators/{id}), so an id carrying a "/" could be stored by the
// collection route and then never addressed: the escaped id would sit in the
// store while a GET on it returns 404, because the server decodes %2F before
// matching the route. An id of "." or ".." has the same problem from the
// browser side: encodeURIComponent leaves both unchanged, and URL parsing
// normalizes the segments away before the request is sent (/lines/. becomes
// /lines/, /lines/.. becomes /), so the stored id could never be reopened
// through its own detail route.
//
// Both resources share the rule and this one helper, so an id a client can
// store through any path (HTTP, chat proposal, YAML config) is an id every route
// can address, and the two message sets are worded the same way.
func resourceIDProblem(kind, id string) error {
	switch {
	case id == "":
		return &ValidationError{Msg: kind + " id is required"}
	case strings.Contains(id, "/"):
		return &ValidationError{Msg: kind + ` id must not contain "/"`}
	case id == "." || id == "..":
		return &ValidationError{Msg: kind + ` id must not be "." or ".."`}
	}
	return nil
}

// lineIDProblem reports the routing problem with a Line id, if any.
func lineIDProblem(id string) error { return resourceIDProblem("line", id) }

// operatorIDProblem reports the routing problem with an operator id, if any.
func operatorIDProblem(id string) error { return resourceIDProblem("operator", id) }

// The delete marker is a server-managed field, never request input: only the
// delete path sets deleted_at. Both create paths (createLine and createOperator)
// therefore clear the marker before the store sees the record, so a body cannot
// create a row that is already hidden from every listing.
