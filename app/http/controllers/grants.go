package controllers

import "luna-dashboard/app/apps"

// Grants is what the signed-in person may do in the projects they see:
// the views ask it before showing a control, so that a member is not
// offered what their role does not have (the routes refuse it anyway:
// Needs). In a template: {{if $.Grants.Can .Project.PublicID "files" "edit"}}.
type Grants struct {
	all bool                   // nothing is known (the projects were not read): hide nothing
	by  map[string]apps.Access // by the project's public id
}

var grantLevels = map[string]apps.Level{"view": apps.View, "edit": apps.Edit, "publish": apps.Publish, "manage": apps.Manage}

// Can reports whether the person has the section of the project at the
// level ("view", "edit", "publish", "manage").
func (g Grants) Can(app, section, level string) bool {
	if g.all {
		return true
	}
	l, ok := grantLevels[level]
	a, known := g.by[app]
	return ok && known && a.Can(section, l)
}

// Owns reports whether the project is the person's own.
func (g Grants) Owns(app string) bool {
	return g.all || g.by[app].Owner
}

// Any reports whether the person has the section at the level in at least
// one project (a list's "New …" button over all projects).
func (g Grants) Any(section, level string) bool {
	if g.all {
		return true
	}
	l, ok := grantLevels[level]
	if !ok {
		return false
	}
	for _, a := range g.by {
		if a.Can(section, l) {
			return true
		}
	}
	return false
}
