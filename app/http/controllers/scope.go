package controllers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"fullstack"
	"fullstack/web"

	"luna-dashboard/app/apps"
	"luna-dashboard/app/filesapi"
	"luna-dashboard/app/models"
	"luna-dashboard/app/pagesapi"
)

// A member's Pages can be narrowed to some pages (apps.Access.Only): the
// data and SEO of those pages and of the records filled in through them.
// Everything that reads or changes a record asks here, by the page the
// record belongs to; what cannot be placed is outside (deny by default).

// accessIn is what the signed-in person may do in the project.
func accessIn(app *fullstack.App, c *web.Ctx, a *models.Application) (apps.Access, error) {
	svc, err := fullstack.Make[*apps.Service](app)
	if err != nil {
		return apps.Access{}, err
	}
	uid, err := userID(c)
	if err != nil {
		return apps.Access{}, err
	}
	return svc.AccessOf(c.Context(), uid, a)
}

// giverAccess is the signed-in person's access as someone who gives
// access on (apps.GiverAccess: a folder within one's folder can be given).
func giverAccess(_ *fullstack.App, c *web.Ctx, svc *apps.Service, uid int64, a *models.Application) (apps.Access, error) {
	return svc.GiverAccess(c.Context(), uid, a)
}

// pageOf is the page a record or a page's own data belongs to: the page
// itself, or the one a record is filled in through; "" for an entry that
// is no page's (nobody with a part of Pages reaches it).
func pageOf(ctx context.Context, cl *pagesapi.Client, app, id string) (string, error) {
	p, err := cl.Page(ctx, app, id)
	if errors.Is(err, pagesapi.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if p.DataOf != nil {
		return *p.DataOf, nil
	}
	return p.ID, nil
}

// reaches reports whether the access reaches the record or page of id.
func reaches(ctx context.Context, cl *pagesapi.Client, acc apps.Access, app, id string) (bool, error) {
	if !acc.Narrowed(apps.SecPages) {
		return true, nil
	}
	owner, err := pageOf(ctx, cl, app, id)
	if err != nil {
		return false, err
	}
	return owner != "" && acc.Sees(apps.SecPages, owner), nil
}

// reach refuses (as not found) a record or page outside what the signed-in
// person's Pages is narrowed to.
func (h Pages) reach(c *web.Ctx, cl *pagesapi.Client, a *models.Application, id string) error {
	acc, err := accessIn(h.App, c, a)
	if err != nil {
		return err
	}
	ok, err := reaches(c.Context(), cl, acc, a.PublicID, id)
	if err != nil {
		return h.unavailable(c, a, err)
	}
	if !ok {
		return web.ErrNotFound
	}
	return nil
}

/* ---------------- Files narrowed to some folders ---------------- */

// folderScope is what a member whose Files is narrowed reaches: the
// folders given to them with everything below. A nil scope is the whole
// of Files. A file at the top of the project, in no folder, is outside.
type folderScope struct {
	inside map[string]bool
	// folders are the folders inside, the given ones as if they lay at the
	// top (what is above them is not shown).
	folders []filesapi.Folder
}

// filesScope reads the scope of an access in a project (nil: not narrowed).
func filesScope(ctx context.Context, cl *filesapi.Client, acc apps.Access, app string) (*folderScope, error) {
	ids, ok := acc.Only(apps.SecFiles)
	if !ok {
		return nil, nil
	}
	all, err := cl.AllFolders(ctx, app)
	if err != nil {
		return nil, err
	}
	kids := map[string][]string{}
	known := map[string]bool{}
	for _, f := range all {
		known[f.ID] = true
		if f.ParentID != nil {
			kids[*f.ParentID] = append(kids[*f.ParentID], f.ID)
		}
	}
	s := &folderScope{inside: map[string]bool{}}
	var walk func(id string)
	walk = func(id string) {
		if s.inside[id] {
			return
		}
		s.inside[id] = true
		for _, k := range kids[id] {
			walk(k)
		}
	}
	for _, id := range ids {
		if known[id] {
			walk(id)
		}
	}
	for _, f := range all {
		if !s.inside[f.ID] {
			continue
		}
		if f.ParentID != nil && !s.inside[*f.ParentID] {
			f.ParentID = nil
		}
		s.folders = append(s.folders, f)
	}
	return s, nil
}

// has reports whether the folder is reached ("" is the top: only the
// whole of Files has it).
func (s *folderScope) has(folder string) bool {
	return s == nil || (folder != "" && s.inside[folder])
}

// hasFile reports whether the file lies in a folder that is reached.
func (s *folderScope) hasFile(f filesapi.File) bool {
	return s == nil || (f.FolderID != nil && s.inside[*f.FolderID])
}

// top lists the given folders (the narrowed member's top level).
func (s *folderScope) top() []filesapi.Folder {
	var out []filesapi.Folder
	for _, f := range s.folders {
		if f.ParentID == nil {
			out = append(out, f)
		}
	}
	return out
}

// scope is the signed-in person's scope in the project's Files.
func (h Files) scope(c *web.Ctx, cl *filesapi.Client, a *models.Application) (*folderScope, error) {
	acc, err := accessIn(h.App, c, a)
	if err != nil {
		return nil, err
	}
	if !acc.Narrowed(apps.SecFiles) {
		return nil, nil
	}
	sc, err := filesScope(c.Context(), cl, acc, a.PublicID)
	if err != nil {
		return nil, h.unavailable(c, a, err)
	}
	return sc, nil
}

// fileWithin refuses (as not found) a file outside the person's folders.
func (h Files) fileWithin(c *web.Ctx, cl *filesapi.Client, a *models.Application, id string) error {
	sc, err := h.scope(c, cl, a)
	if err != nil || sc == nil {
		return err
	}
	f, err := cl.File(c.Context(), a.PublicID, id)
	if errors.Is(err, filesapi.ErrNotFound) {
		return web.ErrNotFound
	}
	if err != nil {
		return h.unavailable(c, a, err)
	}
	if !sc.hasFile(f) {
		return web.ErrNotFound
	}
	return nil
}

// apiWithin decides a forwarded call (the browser's uploader) of someone
// whose Files is narrowed: only what names its folder or file, inside.
// Everything else — lists without a folder, searches over the project,
// the folders' list, multipart uploads (their folder is inside the body)
// — does not pass.
func (h Files) apiWithin(c *web.Ctx, cl *filesapi.Client, a *models.Application, sc *folderScope, path string) bool {
	seg := strings.Split(path, "/")
	q := c.R.URL.Query()
	switch {
	case len(seg) == 1 && seg[0] == "usage":
		return true
	case len(seg) == 1 && seg[0] == "files" && c.R.Method == http.MethodGet:
		return sc.has(q.Get("folder_id")) && q.Get("all") == ""
	case len(seg) == 1 && seg[0] == "uploads":
		// A reservation names where the file goes (folder_id) or what it
		// replaces (replace_id) in its JSON.
		raw, err := io.ReadAll(io.LimitReader(c.R.Body, 64<<10+1))
		c.R.Body = io.NopCloser(io.MultiReader(bytes.NewReader(raw), c.R.Body))
		if err != nil || len(raw) > 64<<10 {
			return false
		}
		var meta struct {
			FolderID  *string `json:"folder_id"`
			ReplaceID string  `json:"replace_id"`
		}
		if json.Unmarshal(raw, &meta) != nil {
			return false
		}
		if meta.ReplaceID != "" {
			f, err := cl.File(c.Context(), a.PublicID, meta.ReplaceID)
			return err == nil && sc.hasFile(f) && (meta.FolderID == nil || sc.has(*meta.FolderID))
		}
		return meta.FolderID != nil && sc.has(*meta.FolderID)
	case len(seg) >= 2 && seg[0] == "files":
		f, err := cl.File(c.Context(), a.PublicID, seg[1])
		return err == nil && sc.hasFile(f)
	}
	return false
}
