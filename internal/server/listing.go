package server

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"strings"
)

// Every list endpoint takes the same query string:
//
//	page   1-based page number (a page past the end gives the last page)
//	size   rows per page, 1 to 100 (default 10)
//	sort   one of the endpoint's sort keys
//	q      free words plus key:value filters, e.g. `home mode:push status:error`
//	ids    "1" returns only the ids of every matching row (for "select all")
//
// and answers {items, total, page, size}.
const (
	defaultPageSize = 10
	maxPageSize     = 100
	maxIDs          = 100000
	maxSearchLen    = 200
	maxTerms        = 8
)

type listReq struct {
	Page, Size int
	Sort       string
	Terms      []string            // free words; every one must match
	Filters    map[string][]string // key -> values; any value of a key, all keys
	IDs        bool
}

type pageJSON[T any] struct {
	Items []T `json:"items"`
	Total int `json:"total"`
	Page  int `json:"page"`
	Size  int `json:"size"`
	// Selectable is how many of the matching rows can be picked for a bulk action, when
	// that is fewer than Total (the signed-in admin cannot delete themself).
	Selectable *int `json:"selectable,omitempty"`
}

type idsJSON[K comparable] struct {
	IDs   []K `json:"ids"`
	Total int `json:"total"`
}

// parseList reads the shared query string. sorts maps a sort key to its ORDER BY clause
// (never user input), def is the key used when none or an unknown one is given, and keys
// are the filter names the endpoint understands.
func parseList(r *http.Request, def string, sorts map[string]string, keys ...string) listReq {
	v := r.URL.Query()
	req := listReq{Page: 1, Size: defaultPageSize, Sort: def, IDs: v.Get("ids") == "1"}
	if n, err := strconv.Atoi(v.Get("page")); err == nil && n > 1 {
		req.Page = n
	}
	if n, err := strconv.Atoi(v.Get("size")); err == nil && n >= 1 {
		req.Size = min(n, maxPageSize)
	}
	if _, ok := sorts[v.Get("sort")]; ok {
		req.Sort = v.Get("sort")
	}
	req.Terms, req.Filters = parseSearch(v.Get("q"), keys)
	return req
}

// parseSearch splits a search string into free words and key:value filters. Words may be
// quoted ("my host"). A "key:value" whose key the endpoint does not know stays a plain
// word, so an IPv6 address or a time typed into the box still searches normally.
func parseSearch(q string, keys []string) ([]string, map[string][]string) {
	if len(q) > maxSearchLen {
		q = q[:maxSearchLen]
	}
	known := map[string]bool{}
	for _, k := range keys {
		known[k] = true
	}
	var terms []string
	filters := map[string][]string{}
	for _, tok := range tokenize(q) {
		if k, val, ok := strings.Cut(tok, ":"); ok && val != "" && known[strings.ToLower(k)] {
			k = strings.ToLower(k)
			filters[k] = append(filters[k], strings.ToLower(val))
			continue
		}
		terms = append(terms, tok)
	}
	if len(terms) > maxTerms {
		terms = terms[:maxTerms]
	}
	return terms, filters
}

func tokenize(s string) []string {
	var out []string
	var cur strings.Builder
	quoted := false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		switch {
		case r == '"':
			quoted = !quoted
		case (r == ' ' || r == '\t') && !quoted:
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

// query builds one SELECT. Conditions are ANDed; placeholders keep every value out of the SQL.
type query struct {
	sel, from, order string
	where            []string
	args             []any
}

func (q *query) and(cond string, args ...any) {
	q.where = append(q.where, cond)
	q.args = append(q.args, args...)
}

// like is a case-insensitive "contains" with the wildcards of the term made literal.
func like(term string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(term) + "%"
}

// terms requires every free word to appear in at least one of the columns.
func (q *query) terms(req listReq, cols ...string) {
	for _, t := range req.Terms {
		parts := make([]string, len(cols))
		args := make([]any, len(cols))
		for i, c := range cols {
			parts[i] = c + ` LIKE ? ESCAPE '\'`
			args[i] = like(t)
		}
		q.and("("+strings.Join(parts, " OR ")+")", args...)
	}
}

// in adds `col IN (...)` for every value the user gave for the filter key, keeping only
// values that map to something in allowed (a nil map allows any value). A value that is
// not allowed matches nothing, so a typo shows an empty list rather than everything.
func (q *query) in(req listReq, key, col string, allowed map[string]string) {
	vals := req.Filters[key]
	if len(vals) == 0 {
		return
	}
	var ph []string
	var args []any
	for _, v := range vals {
		if allowed != nil {
			m, ok := allowed[v]
			if !ok {
				continue
			}
			v = m
		}
		ph = append(ph, "?")
		args = append(args, v)
	}
	if len(ph) == 0 {
		q.and("0")
		return
	}
	q.and(col+" IN ("+strings.Join(ph, ",")+")", args...)
}

func (q *query) whereSQL() string {
	if len(q.where) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(q.where, " AND ")
}

// listPage runs the count and then the page. The page is clamped to the last one, so a
// list that shrank (a deleted row, a narrower search) never answers with an empty page.
func listPage[T any](ctx context.Context, d *sql.DB, q query, req listReq, scan func(*sql.Rows) (T, error)) (pageJSON[T], error) {
	out := pageJSON[T]{Items: []T{}, Size: req.Size}
	if err := d.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+q.from+q.whereSQL(), q.args...).Scan(&out.Total); err != nil {
		return out, err
	}
	pages := max(1, (out.Total+req.Size-1)/req.Size)
	out.Page = min(req.Page, pages)
	args := append(append([]any{}, q.args...), req.Size, (out.Page-1)*req.Size)
	rows, err := d.QueryContext(ctx, "SELECT "+q.sel+" FROM "+q.from+q.whereSQL()+" ORDER BY "+q.order+" LIMIT ? OFFSET ?", args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, item)
	}
	return out, rows.Err()
}

// listIDs returns the key of every matching row in list order, for "select all 240".
func listIDs[K comparable](ctx context.Context, d *sql.DB, q query, idCol string) (idsJSON[K], error) {
	out := idsJSON[K]{IDs: []K{}}
	rows, err := d.QueryContext(ctx, "SELECT "+idCol+" FROM "+q.from+q.whereSQL()+" ORDER BY "+q.order+" LIMIT ?",
		append(append([]any{}, q.args...), maxIDs)...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var k K
		if err := rows.Scan(&k); err != nil {
			return out, err
		}
		out.IDs = append(out.IDs, k)
	}
	out.Total = len(out.IDs)
	return out, rows.Err()
}

// serveList answers one list request in either shape (a page, or just the ids).
func serveList[T any, K comparable](w http.ResponseWriter, r *http.Request, d *sql.DB, q query, req listReq, idCol string, scan func(*sql.Rows) (T, error), after func(*pageJSON[T]) error) {
	if req.IDs {
		ids, err := listIDs[K](r.Context(), d, q, idCol)
		if err != nil {
			apiError(w, http.StatusInternalServerError, "database error")
			return
		}
		writeJSON(w, http.StatusOK, ids)
		return
	}
	page, err := listPage(r.Context(), d, q, req, scan)
	if err == nil && after != nil {
		err = after(&page)
	}
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// pageSlice pages a list that is already in memory (the backup files).
func pageSlice[T any](all []T, req listReq) pageJSON[T] {
	out := pageJSON[T]{Items: []T{}, Total: len(all), Size: req.Size}
	pages := max(1, (len(all)+req.Size-1)/req.Size)
	out.Page = min(req.Page, pages)
	lo := (out.Page - 1) * req.Size
	out.Items = append(out.Items, all[lo:min(len(all), lo+req.Size)]...)
	return out
}

// matchAll reports whether every free word occurs in at least one of the texts.
func matchAll(terms []string, texts ...string) bool {
	for _, t := range terms {
		t = strings.ToLower(t)
		found := false
		for _, s := range texts {
			if strings.Contains(strings.ToLower(s), t) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
