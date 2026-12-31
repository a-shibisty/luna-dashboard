package controllers

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"fullstack"
	"fullstack/web"

	"luna-dashboard/app/apps"
	"luna-dashboard/app/filesapi"
	"luna-dashboard/app/formsapi"
	"luna-dashboard/app/pagesapi"
)

// The lists' group actions: the rows ticked on the page (item=app/id, at
// most a page of them) are deleted one by one; the list then says how many
// went and names the ones that did not.

// bulkTime is how long a group may take; what is left then has failed.
const bulkTime = 30 * time.Second

// DeletePages is POST /pages/delete: the ticked entries.
func (h Lists) DeletePages(c *web.Ctx) error {
	cl, err := fullstack.Make[*pagesapi.Client](h.App)
	if err != nil {
		return err
	}
	return h.deleteTicked(c, "/pages", func(ctx context.Context, app, id string) error {
		e, err := cl.Entry(ctx, app, id)
		if err == nil {
			err = deleteEntry(ctx, cl, app, e)
		}
		if errors.Is(err, pagesapi.ErrNotFound) {
			return nil // gone already, e.g. with the page of its design
		}
		return err
	})
}

// DeleteForms is POST /forms/delete: the ticked forms with their submissions.
func (h Lists) DeleteForms(c *web.Ctx) error {
	cl, err := fullstack.Make[*formsapi.Client](h.App)
	if err != nil {
		return err
	}
	return h.deleteTicked(c, "/forms", func(ctx context.Context, app, id string) error {
		if err := cl.DeleteForm(ctx, app, id); !errors.Is(err, formsapi.ErrNotFound) {
			return err
		}
		return nil
	})
}

// DeleteFiles is POST /files/delete: the ticked files.
func (h Lists) DeleteFiles(c *web.Ctx) error {
	cl, err := fullstack.Make[*filesapi.Client](h.App)
	if err != nil {
		return err
	}
	return h.deleteTicked(c, "/files", func(ctx context.Context, app, id string) error {
		if err := cl.DeleteFile(ctx, app, id); !errors.Is(err, filesapi.ErrNotFound) {
			return err
		}
		return nil
	})
}

func (h Lists) deleteTicked(c *web.Ctx, list string, del func(ctx context.Context, app, id string) error) error {
	if err := c.R.ParseForm(); err != nil {
		return web.Error(http.StatusBadRequest, "The form could not be read.")
	}
	svc, err := fullstack.Make[*apps.Service](h.App)
	if err != nil {
		return err
	}
	uid, err := userID(c)
	if err != nil {
		return err
	}
	all, err := svc.AppsOf(c.Context(), uid)
	if err != nil {
		return err
	}
	own := map[string]bool{}
	for _, a := range all {
		own[a.PublicID] = true
	}
	// Everything is checked before anything is deleted.
	var items []string
	seen := map[string]bool{}
	for _, it := range c.R.PostForm["item"] {
		app, id, ok := strings.Cut(it, "/")
		if !ok || !own[app] || id == "" || id == "." || id == ".." || strings.Contains(id, "/") {
			return web.ErrNotFound
		}
		if !seen[it] {
			seen[it] = true
			items = append(items, it)
		}
	}
	if len(items) > rowsPerPage {
		return web.Error(http.StatusBadRequest, "Too many rows at once.")
	}
	ctx, cancel := context.WithTimeout(c.Context(), bulkTime)
	defer cancel()
	var failed []string
	for _, it := range items {
		app, id, _ := strings.Cut(it, "/")
		if err := del(ctx, app, id); err != nil {
			h.App.Log.Error("lists: deleting a ticked row", "list", list, "app", app, "id", id, "error", err)
			failed = append(failed, it)
		}
	}
	return c.Redirect(http.StatusSeeOther, afterBulk(c, list, len(items)-len(failed), failed))
}

// afterBulk is the list the rows were ticked on, with what happened.
func afterBulk(c *web.Ctx, list string, deleted int, failed []string) string {
	v := backQuery(c, list)
	if v == nil {
		v = url.Values{}
	}
	if deleted > 0 {
		v.Set("done", "deleted")
		v.Set("count", strconv.Itoa(deleted))
	}
	if len(failed) > 0 {
		v["failed"] = failed
	}
	if len(v) == 0 {
		return list
	}
	return list + "?" + v.Encode()
}

// noteFailed keeps the name of a row the last group action could not
// delete (?failed=app/id). The caller holds ls.mu.
func (ls *list) noteFailed(app, id, name string) {
	if ls.failed[app+"/"+id] {
		ls.failedNames = append(ls.failedNames, name)
	}
}

// deletedNotice is what a list says after a deletion.
func (ls *list) deletedNotice() string {
	if ls.c.Query("done") != "deleted" {
		return ""
	}
	if n, err := strconv.Atoi(ls.c.Query("count")); err == nil && n > 0 {
		return ls.l.T("Deleted: %d.", n)
	}
	return ls.l.T("Deleted.")
}

// failedNotice names the rows a group action could not delete; those the
// list no longer shows are only counted.
func (ls *list) failedNotice() string {
	if len(ls.failed) == 0 {
		return ""
	}
	if len(ls.failedNames) == 0 {
		return ls.l.T("Could not delete: %d. Try again in a moment.", len(ls.failed))
	}
	names := strings.Join(ls.failedNames, ", ")
	if rest := len(ls.failed) - len(ls.failedNames); rest > 0 {
		names += ls.l.T(" and %d more", rest)
	}
	return ls.l.T("Could not delete: %s. Try again in a moment.", names)
}
