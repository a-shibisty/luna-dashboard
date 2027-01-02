package controllers

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"fullstack"
	"fullstack/web"

	"luna-dashboard/app/apps"
	"luna-dashboard/app/authapi"
	"luna-dashboard/app/filesapi"
	"luna-dashboard/app/formsapi"
	"luna-dashboard/app/locale"
	"luna-dashboard/app/pagesapi"
	"luna-dashboard/app/scriptsapi"
)

// What is done to the ticked rows of a list (and to one row by its quick
// delete): POST /bulk/{list} with item=<project>|<id> (one or many), an
// action and the address to come back to. A list spans projects, so every
// item names its own; each project is checked to be the developer's.

// Bulk is a list's bar of actions for its ticked rows.
type Bulk struct {
	List    string
	Actions []Option
	Back    string // the list's address, to return to
	// After an action: how many rows it was done to, and how many failed.
	Done, Failed int
	Shown        bool
}

// bulkActions are the actions of every list, in the bar's order; the
// first of a pair is the action, the second its title.
var bulkActions = map[string][]string{
	"pages":     {"publish", "Publish", "delete", "Delete"},
	"templates": {"delete", "Delete"},
	"fields":    {"delete", "Delete"},
	"forms":     {"delete", "Delete"},
	"scripts":   {"delete", "Delete"},
	"files":     {"delete", "Delete"},
	"users":     {"delete", "Delete"},
}

const maxBulk = 200

// bulk gives the list its tick column and its bar (call it before cols).
func (ls *list) bulk(name string) { ls.tick = newBulk(ls.c, ls.l, name) }

// newBulk is the bar of a list's bulk actions for the page being shown.
func newBulk(c *web.Ctx, l *locale.Lang, name string) *Bulk {
	b := &Bulk{List: name, Back: c.R.URL.RequestURI()}
	pairs := bulkActions[name]
	for i := 0; i+1 < len(pairs); i += 2 {
		b.Actions = append(b.Actions, Option{Value: pairs[i], Title: l.T(pairs[i+1])})
	}
	// ?saved=bulk-<done>-<failed>
	if rest, ok := strings.CutPrefix(c.Query("saved"), "bulk-"); ok {
		d, f, _ := strings.Cut(rest, "-")
		b.Done, _ = strconv.Atoi(d)
		b.Failed, _ = strconv.Atoi(f)
		b.Shown = true
		// The note is for once: the address to return to does not carry it.
		if u, err := url.Parse(b.Back); err == nil {
			q := u.Query()
			q.Del("saved")
			u.RawQuery = q.Encode()
			b.Back = u.RequestURI()
		}
	}
	return b
}

// localBack is a path of the dashboard to return to, or the list itself.
func localBack(back, list string) string {
	if strings.HasPrefix(back, "/") && !strings.HasPrefix(back, "//") && !strings.ContainsAny(back, "\\\r\n") {
		return back
	}
	return "/" + list
}

// Bulk is POST /bulk/{list}.
func (h Lists) Bulk(c *web.Ctx) error {
	name := c.Param("list")
	pairs, ok := bulkActions[name]
	if !ok {
		return web.ErrNotFound
	}
	if err := c.R.ParseForm(); err != nil {
		return web.Error(http.StatusBadRequest, "The form could not be read.")
	}
	action, allowed := c.R.PostForm.Get("action"), false
	for i := 0; i+1 < len(pairs); i += 2 {
		allowed = allowed || pairs[i] == action
	}
	items := c.R.PostForm["item"]
	if !allowed || len(items) > maxBulk {
		return web.Error(http.StatusBadRequest, "No such action.")
	}
	back := localBack(c.R.PostForm.Get("back"), name)
	svc, err := Apps{App: h.App}.svc()
	if err != nil {
		return err
	}
	uid, err := userID(c)
	if err != nil {
		return err
	}
	do, err := h.bulkDo(name, action)
	if err != nil {
		return err
	}
	mine := map[string]bool{}
	accs := map[string]apps.Access{}
	done, failed := 0, 0
	for _, it := range items {
		app, id, ok := strings.Cut(it, "|")
		if !ok || app == "" || id == "" {
			failed++
			continue
		}
		if _, seen := mine[app]; !seen {
			// The list's section at the action's level: deleting is
			// "manage", publishing "publish" (the lists' names are the
			// sections').
			level := apps.Manage
			if action == "publish" {
				level = apps.Publish
			}
			_, acc, err := svc.AppFor(c.Context(), uid, app, name, level)
			if err != nil && !errors.Is(err, apps.ErrNotFound) {
				return err
			}
			mine[app], accs[app] = err == nil, acc
		}
		if !mine[app] {
			failed++ // not the developer's project
			continue
		}
		// Pages narrowed to some pages: only their rows.
		if name == "pages" && accs[app].Narrowed(apps.SecPages) {
			cl, err := fullstack.Make[*pagesapi.Client](h.App)
			if err != nil {
				return err
			}
			if ok, err := reaches(c.Context(), cl, accs[app], app, id); err != nil || !ok {
				failed++
				continue
			}
		}
		// Forms or Scripting narrowed to some of theirs: only they (the
		// lists' names are the sections').
		if (name == "forms" || name == "scripts") && !accs[app].Sees(name, id) {
			failed++
			continue
		}
		// Files narrowed to some folders: only the files in them.
		if name == "files" && accs[app].Narrowed(apps.SecFiles) {
			cl, err := fullstack.Make[*filesapi.Client](h.App)
			if err != nil {
				return err
			}
			sc, err := filesScope(c.Context(), cl, accs[app], app)
			if err != nil {
				failed++
				continue
			}
			if f, err := cl.File(c.Context(), app, id); err != nil || !sc.hasFile(f) {
				failed++
				continue
			}
		}
		if err := do(c.Context(), app, id); err != nil {
			h.App.Log.Warn("bulk", "list", name, "action", action, "error", err)
			failed++
			continue
		}
		done++
	}
	u, _ := url.Parse(back)
	q := u.Query()
	q.Set("saved", "bulk-"+strconv.Itoa(done)+"-"+strconv.Itoa(failed))
	u.RawQuery = q.Encode()
	return c.Redirect(http.StatusSeeOther, u.RequestURI())
}

var errSkipped = errors.New("not done to this row")

// bulkDo is what an action does to one row of a list.
func (h Lists) bulkDo(list, action string) (func(ctx context.Context, app, id string) error, error) {
	switch list {
	case "pages", "templates", "fields":
		cl, err := fullstack.Make[*pagesapi.Client](h.App)
		if err != nil {
			return nil, err
		}
		switch {
		case list == "fields":
			return func(ctx context.Context, app, id string) error {
				return gone(cl.DeleteTemplate(ctx, app, id), pagesapi.ErrNotFound)
			}, nil
		case list == "templates":
			// A design: it goes with the records that show it (luna-pages).
			return func(ctx context.Context, app, id string) error {
				p, err := cl.Page(ctx, app, id)
				if err != nil {
					return err
				}
				if p.DataOf != nil {
					return errSkipped // a record: Pages
				}
				return cl.DeletePage(ctx, app, id)
			}, nil
		case action == "delete":
			// Pages: a record goes with its data; an entry without a page by
			// itself; a page with a design of its own is the page editor's.
			return func(ctx context.Context, app, id string) error {
				p, err := cl.Page(ctx, app, id)
				switch {
				case errors.Is(err, pagesapi.ErrNotFound):
					e, err := cl.Entry(ctx, app, id)
					if err != nil {
						return err
					}
					return cl.DeleteEntry(ctx, app, id, e.Version)
				case err != nil:
					return err
				case p.DataOf == nil:
					return errSkipped
				}
				return cl.DeletePage(ctx, app, id)
			}, nil
		default: // publish
			return func(ctx context.Context, app, id string) error {
				p, perr := cl.Page(ctx, app, id)
				if perr != nil && !errors.Is(perr, pagesapi.ErrNotFound) {
					return perr
				}
				hasPage := perr == nil
				if hasPage && p.DataOf != nil {
					return cl.PublishPage(ctx, app, id) // a record: its data goes live with it
				}
				e, eerr := cl.Entry(ctx, app, id)
				switch {
				case errors.Is(eerr, pagesapi.ErrNotFound) && hasPage:
					return cl.PublishValues(ctx, app, id) // a page without data: its SEO values
				case eerr != nil:
					return eerr
				}
				// The data of a page with its own design, or an entry without a page.
				if _, err := cl.PublishEntry(ctx, app, id, e.Version); err != nil {
					return err
				}
				if hasPage {
					return cl.PublishValues(ctx, app, id)
				}
				return nil
			}, nil
		}
	case "forms":
		cl, err := fullstack.Make[*formsapi.Client](h.App)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, app, id string) error {
			return gone(cl.DeleteForm(ctx, app, id), formsapi.ErrNotFound)
		}, nil
	case "scripts":
		cl, err := fullstack.Make[*scriptsapi.Client](h.App)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, app, id string) error {
			return gone(cl.Delete(ctx, app, id), scriptsapi.ErrNotFound)
		}, nil
	case "files":
		cl, err := fullstack.Make[*filesapi.Client](h.App)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, app, id string) error {
			return gone(cl.DeleteFile(ctx, app, id), filesapi.ErrNotFound)
		}, nil
	case "users":
		cl, err := fullstack.Make[*authapi.Client](h.App)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, app, id string) error {
			return gone(cl.DeleteUser(ctx, app, id), authapi.ErrNotFound)
		}, nil
	}
	return nil, web.ErrNotFound
}

// gone: what is deleted already is deleted.
func gone(err, notFound error) error {
	if errors.Is(err, notFound) {
		return nil
	}
	return err
}
