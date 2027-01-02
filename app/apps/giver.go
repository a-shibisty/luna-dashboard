package apps

import (
	"context"

	"fullstack"

	"luna-dashboard/app/filesapi"
	"luna-dashboard/app/models"
)

// GiverAccess is the user's access as someone who gives access on: the
// same as AccessOf, except that Files narrowed to some folders names every
// folder inside them (read from luna-files), so that a folder within one's
// folder can be given by itself, and an invitation that offers one stays
// alive. When luna-files cannot be asked it is the plain access: only the
// folders themselves can be given then.
func (s *Service) GiverAccess(ctx context.Context, userID int64, a *models.Application) (Access, error) {
	acc, err := s.AccessOf(ctx, userID, a)
	if err != nil {
		return acc, err
	}
	given, ok := acc.Only(SecFiles)
	if !ok {
		return acc, nil
	}
	cl, err := fullstack.Make[*filesapi.Client](s.app)
	if err != nil || !cl.Configured() {
		return acc, nil
	}
	all, err := cl.AllFolders(ctx, a.PublicID)
	if err != nil {
		return acc, nil
	}
	kids := map[string][]string{}
	known := map[string]bool{}
	for _, f := range all {
		known[f.ID] = true
		if f.ParentID != nil {
			kids[*f.ParentID] = append(kids[*f.ParentID], f.ID)
		}
	}
	inside := map[string]bool{}
	var ids []string
	var walk func(id string)
	walk = func(id string) {
		if inside[id] {
			return
		}
		inside[id] = true
		ids = append(ids, id)
		for _, k := range kids[id] {
			walk(k)
		}
	}
	for _, id := range given {
		if known[id] {
			walk(id)
		} else if !inside[id] {
			inside[id] = true
			ids = append(ids, id) // a folder that is gone: still theirs by id
		}
	}
	return acc.WithOnly(SecFiles, ids), nil
}
