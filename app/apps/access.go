package apps

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strings"

	database "fullstack-orm"
	"orm"

	"luna-dashboard/app/models"
)

// Sharing a project: who may do what in it.
//
// A project has one owner (and, when it belongs to a team, the team's
// owners and admins), who may do everything. Everyone else is a member:
// a role — a named set of levels, one per section of the dashboard — and
// grants, the sections the role is overridden in. What a request needs is
// a section and a level; Access.Can answers it. Nothing is allowed by
// being forgotten: a section that is not named is "none".

// Level is how much of a section someone has. Each includes the ones before.
type Level int

const (
	None    Level = iota // the section is not there
	View                 // read
	Edit                 // create and change
	Publish              // also make live (publish, switch on, send)
	Manage               // also delete, and the section's own settings
)

var levelNames = []string{"none", "view", "edit", "publish", "manage"}

func (l Level) String() string {
	if l < None || l > Manage {
		return "none"
	}
	return levelNames[l]
}

// ParseLevel reads a level's name; ok is false for anything else.
func ParseLevel(s string) (Level, bool) {
	for i, n := range levelNames {
		if n == s {
			return Level(i), true
		}
	}
	return None, false
}

// Levels are the levels in order, for forms.
func Levels() []Level { return []Level{None, View, Edit, Publish, Manage} }

// The sections: the sidebar's.
const (
	SecPages     = "pages"     // the data of the pages and their SEO
	SecTemplates = "templates" // the designs, the page editor
	SecFields    = "fields"    // Custom Fields
	SecForms     = "forms"     // forms and what visitors sent
	SecScripts   = "scripts"
	SecMessages  = "messages"
	SecFiles     = "files"
	SecUsers     = "users" // the site's visitors
	SecVault     = "vault"
	SecSettings  = "settings" // the name, API keys, Site and SEO, members
)

// Sections are the sections in the sidebar's order.
var Sections = []string{SecPages, SecTemplates, SecFields, SecForms, SecScripts, SecMessages, SecFiles, SecUsers, SecVault, SecSettings}

func isSection(s string) bool {
	for _, x := range Sections {
		if x == s {
			return true
		}
	}
	return false
}

// Role is a named set of levels.
type Role struct {
	Key, Title string
	Levels     map[string]Level
}

func all(l Level) map[string]Level {
	m := map[string]Level{}
	for _, s := range Sections {
		m[s] = l
	}
	return m
}

// Roles are the roles a project is shared by, the least first. A section
// a role does not name is None.
var Roles = []Role{
	{"viewer", "Viewer", map[string]Level{SecPages: View, SecTemplates: View, SecFields: View, SecForms: View, SecScripts: View, SecFiles: View}},
	{"editor", "Content editor", map[string]Level{SecPages: Edit, SecTemplates: View, SecFields: View, SecForms: View, SecFiles: Edit}},
	{"publisher", "Content publisher", map[string]Level{SecPages: Publish, SecTemplates: View, SecFields: View, SecForms: View, SecFiles: Edit}},
	{"designer", "Designer", map[string]Level{SecPages: Publish, SecTemplates: Manage, SecFields: Manage, SecForms: Manage, SecScripts: View, SecFiles: Manage}},
	{"developer", "Developer", map[string]Level{SecPages: Manage, SecTemplates: Manage, SecFields: Manage, SecForms: Manage, SecScripts: Manage,
		SecMessages: Manage, SecFiles: Manage, SecUsers: Manage, SecVault: View, SecSettings: View}},
	{"admin", "Admin", all(Manage)},
}

// RoleOf finds a role by its key.
func RoleOf(key string) (Role, bool) {
	for _, r := range Roles {
		if r.Key == key {
			return r, true
		}
	}
	return Role{}, false
}

// Access is what someone may do in one project.
type Access struct {
	// Owner: the project's owner, or an owner or admin of its team. Only an
	// owner deletes the project.
	Owner  bool
	Role   string // a member's role ("" for an owner)
	levels map[string]Level
	// only narrows a section to some of its things (Pages: the pages
	// whose data the member works with); a section not in it is whole.
	only map[string][]string
}

// NarrowSections are the sections that can be narrowed to some of their
// things. Pages: to the pages (designs) whose data and SEO are reached;
// Files: to folders, with everything below them; Forms: to forms, with
// what visitors sent through them; Scripting: to scripts, with their runs.
var NarrowSections = []string{SecPages, SecFiles, SecForms, SecScripts}

// thingRE is the id of a thing a section is narrowed to: a UUID (a page,
// a folder) or a form's id. No comma: ids are kept comma-separated.
var thingRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func validThing(id string) bool { return thingRE.MatchString(id) }

// MaxOnly is how many things a section can be narrowed to.
const MaxOnly = 100

func narrowable(section string) bool {
	for _, s := range NarrowSections {
		if s == section {
			return true
		}
	}
	return false
}

// Only is what the section is narrowed to; ok is false when it is whole
// (or closed: a closed section has nothing to narrow).
func (a Access) Only(section string) (ids []string, ok bool) {
	if a.Owner || a.levels[section] <= None {
		return nil, false
	}
	ids, ok = a.only[section]
	return ids, ok
}

// WithOnly is the access with a narrowed section's things replaced by
// ids: for things that hold others (a folder of Files holds folders), the
// caller, who knows the tree, names everything inside what is given, so
// that a part of a part can be given. A section that is not narrowed
// stays whole; nothing else changes.
func (a Access) WithOnly(section string, ids []string) Access {
	if !a.Narrowed(section) {
		return a
	}
	only := map[string][]string{}
	for s, v := range a.only {
		only[s] = v
	}
	only[section] = ids
	a.only = only
	return a
}

// Narrowed reports whether the section is open for some of its things only.
func (a Access) Narrowed(section string) bool {
	_, ok := a.Only(section)
	return ok
}

// Sees reports whether the thing of the section is within what is open
// (always, for a section that is not narrowed). It says nothing of the
// level: ask Can as well.
func (a Access) Sees(section, id string) bool {
	ids, ok := a.Only(section)
	if !ok {
		return true
	}
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// Can reports whether the section is open at the level.
func (a Access) Can(section string, level Level) bool {
	if a.Owner {
		return true
	}
	return level > None && a.levels[section] >= level
}

// Level is the level of a section.
func (a Access) Level(section string) Level {
	if a.Owner {
		return Manage
	}
	return a.levels[section]
}

// Any reports whether anything at all is open.
func (a Access) Any() bool {
	if a.Owner {
		return true
	}
	for _, l := range a.levels {
		if l > None {
			return true
		}
	}
	return false
}

// Covers reports whether a has at least everything b has: what someone
// may hand to another (nobody gives more than they have).
func (a Access) Covers(b Access) bool {
	if a.Owner {
		return true
	}
	if b.Owner {
		return false
	}
	for _, s := range Sections {
		if b.levels[s] > a.levels[s] {
			return false
		}
	}
	// Someone with a part of a section does not give the whole of it, nor
	// another part.
	for _, s := range NarrowSections {
		if !a.Narrowed(s) || b.levels[s] <= None {
			continue
		}
		theirs, ok := b.Only(s)
		if !ok {
			return false
		}
		for _, id := range theirs {
			if !a.Sees(s, id) {
				return false
			}
		}
	}
	return true
}

// owner is an owner's access.
func owner() Access { return Access{Owner: true} }

// ParseGrants reads a member's overrides (JSON: section → level name),
// keeping only real sections and levels.
func ParseGrants(raw string) map[string]Level {
	var in map[string]string
	out := map[string]Level{}
	if json.Unmarshal([]byte(raw), &in) != nil {
		return out
	}
	for s, name := range in {
		if l, ok := ParseLevel(name); ok && isSection(s) {
			out[s] = l
		}
	}
	return out
}

// EncodeGrants writes overrides, leaving out what the role gives anyway.
func EncodeGrants(role Role, grants map[string]Level) string {
	return EncodeGrantsOnly(role, grants, nil)
}

// onlyKey is where a section's narrowing is kept among the overrides
// ("pages.only": the ids, comma-separated): no section has a dot in its
// name, so ParseGrants passes it by.
func onlyKey(section string) string { return section + ".only" }

// EncodeGrantsOnly writes overrides and what sections are narrowed to. A
// narrowing is kept for a section that can be narrowed and is open; ids
// that are not ids are dropped. A section named in only is narrowed even
// when no id is left (it then opens nothing); leave a section out of only
// to keep it whole.
func EncodeGrantsOnly(role Role, grants map[string]Level, only map[string][]string) string {
	out := map[string]string{}
	level := map[string]Level{}
	for s, l := range role.Levels {
		level[s] = l
	}
	for s, l := range grants {
		if isSection(s) && l >= None && l <= Manage {
			level[s] = l
			if role.Levels[s] != l {
				out[s] = l.String()
			}
		}
	}
	for s, ids := range only {
		if !narrowable(s) || level[s] <= None {
			continue
		}
		var keep []string
		seen := map[string]bool{}
		for _, id := range ids {
			if validThing(id) && !seen[id] && len(keep) < MaxOnly {
				seen[id] = true
				keep = append(keep, id)
			}
		}
		// Asked for and left with nothing: the section opens nothing (it
		// is never widened to the whole by a bad list).
		sort.Strings(keep)
		out[onlyKey(s)] = strings.Join(keep, ",")
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// ParseOnly reads what sections are narrowed to from a member's overrides.
func ParseOnly(raw string) map[string][]string {
	var in map[string]string
	if json.Unmarshal([]byte(raw), &in) != nil {
		return nil
	}
	var out map[string][]string
	for _, s := range NarrowSections {
		v, ok := in[onlyKey(s)]
		if !ok {
			continue
		}
		var ids []string
		for _, id := range strings.Split(v, ",") {
			if validThing(id) {
				ids = append(ids, id)
			}
		}
		if out == nil {
			out = map[string][]string{}
		}
		// A narrowing that names nothing readable opens nothing (never the
		// whole section).
		out[s] = ids
	}
	return out
}

// MemberAccess is a role with its overrides.
func MemberAccess(roleKey, grants string) Access {
	role, ok := RoleOf(roleKey)
	if !ok {
		return Access{Role: roleKey, levels: map[string]Level{}} // an unknown role opens nothing
	}
	levels := map[string]Level{}
	for s, l := range role.Levels {
		levels[s] = l
	}
	for s, l := range ParseGrants(grants) {
		levels[s] = l
	}
	return Access{Role: roleKey, levels: levels, only: ParseOnly(grants)}
}

// Shared is a project with what the user may do in it.
type Shared struct {
	models.Application
	Access Access
}

func (s *Service) membersRepo() (*orm.Repository[models.Member], error) {
	return database.Repo[models.Member](s.app)
}

func (s *Service) teamMembersRepo() (*orm.Repository[models.TeamMember], error) {
	return database.Repo[models.TeamMember](s.app)
}

// teamAdmin reports whether the user is an owner or admin of the team.
func (s *Service) teamAdmin(ctx context.Context, userID, teamID int64) (bool, error) {
	repo, err := s.teamMembersRepo()
	if err != nil {
		return false, err
	}
	m, err := repo.Where("team_id", "=", teamID).Where("user_id", "=", userID).First(ctx)
	if errors.Is(err, orm.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return m.Role == "owner" || m.Role == "admin", nil
}

// AccessOf is what the user may do in the project: everything for its
// owner and its team's owners and admins, a member's role and grants, or
// nothing (the zero Access).
func (s *Service) AccessOf(ctx context.Context, userID int64, a *models.Application) (Access, error) {
	if a.UserID == userID {
		return owner(), nil
	}
	// The team's word: everything for its owners and admins, the team's
	// role in its projects for a plain member.
	var team Access
	if a.TeamID != nil {
		tm, err := s.teamMember(ctx, userID, *a.TeamID)
		if err != nil {
			return Access{}, err
		}
		if tm != nil {
			if tm.Role == TeamOwner || tm.Role == TeamAdmin {
				return owner(), nil
			}
			team = MemberAccess(tm.ProjectRole, "")
		}
	}
	repo, err := s.membersRepo()
	if err != nil {
		return Access{}, err
	}
	m, err := repo.Where("application_id", "=", a.ID).Where("user_id", "=", userID).First(ctx)
	if errors.Is(err, orm.ErrNotFound) {
		return team, nil
	}
	if err != nil {
		return Access{}, err
	}
	// A membership of the project itself is the more exact word: it
	// stands, unless the team gives more in every section.
	own := MemberAccess(m.Role, m.Grants)
	if team.Covers(own) {
		return team, nil
	}
	return own, nil
}

// AppFor returns the project when the user has the section at the level
// in it, with their access; otherwise ErrNotFound (a project one has no
// such access to is not there, as someone else's always was).
func (s *Service) AppFor(ctx context.Context, userID int64, publicID, section string, level Level) (*models.Application, Access, error) {
	if !validUUID(publicID) {
		return nil, Access{}, ErrNotFound
	}
	repo, err := s.appsRepo()
	if err != nil {
		return nil, Access{}, err
	}
	a, err := repo.Where("public_id", "=", publicID).First(ctx)
	if errors.Is(err, orm.ErrNotFound) {
		return nil, Access{}, ErrNotFound
	}
	if err != nil {
		return nil, Access{}, err
	}
	acc, err := s.AccessOf(ctx, userID, a)
	if err != nil {
		return nil, Access{}, err
	}
	if !acc.Can(section, level) {
		return nil, Access{}, ErrNotFound
	}
	return a, acc, nil
}

// AppAny returns the project when the user has anything at all in it.
func (s *Service) AppAny(ctx context.Context, userID int64, publicID string) (*models.Application, Access, error) {
	if !validUUID(publicID) {
		return nil, Access{}, ErrNotFound
	}
	repo, err := s.appsRepo()
	if err != nil {
		return nil, Access{}, err
	}
	a, err := repo.Where("public_id", "=", publicID).First(ctx)
	if errors.Is(err, orm.ErrNotFound) {
		return nil, Access{}, ErrNotFound
	}
	if err != nil {
		return nil, Access{}, err
	}
	acc, err := s.AccessOf(ctx, userID, a)
	if err != nil {
		return nil, Access{}, err
	}
	if !acc.Any() {
		return nil, Access{}, ErrNotFound
	}
	return a, acc, nil
}

// AppsFor lists the projects the user has the section at the level in:
// their own, their teams' and the ones shared with them, newest first.
// An empty section means "anything at all" (the project picker).
func (s *Service) AppsFor(ctx context.Context, userID int64, section string, level Level) ([]Shared, error) {
	repo, err := s.appsRepo()
	if err != nil {
		return nil, err
	}
	own, err := repo.Where("user_id", "=", userID).OrderByDesc("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Shared, 0, len(own))
	seen := map[int64]bool{}
	for _, a := range own {
		seen[a.ID] = true
		out = append(out, Shared{a, owner()})
	}
	// The teams the user runs.
	tm, err := s.teamMembersRepo()
	if err != nil {
		return nil, err
	}
	teams, err := tm.Where("user_id", "=", userID).Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, t := range teams {
		list, err := repo.Where("team_id", "=", t.TeamID).Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, a := range list {
			if seen[a.ID] {
				continue
			}
			// The whole word (the team's and the project's own membership).
			acc, err := s.AccessOf(ctx, userID, &a)
			if err != nil {
				return nil, err
			}
			if (section == "" && !acc.Any()) || (section != "" && !acc.Can(section, level)) {
				continue
			}
			seen[a.ID] = true
			out = append(out, Shared{a, acc})
		}
	}
	// The projects shared with the user.
	mr, err := s.membersRepo()
	if err != nil {
		return nil, err
	}
	ms, err := mr.Where("user_id", "=", userID).Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, m := range ms {
		if seen[m.ApplicationID] {
			continue
		}
		acc := MemberAccess(m.Role, m.Grants)
		if (section == "" && !acc.Any()) || (section != "" && !acc.Can(section, level)) {
			continue
		}
		a, err := repo.Find(ctx, m.ApplicationID)
		if errors.Is(err, orm.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		seen[a.ID] = true
		out = append(out, Shared{*a, acc})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out, nil
}

/* ---------------- members ---------------- */

// ErrMember: the membership cannot be made or changed that way.
type MemberError struct {
	Field, Message string
	// NoAccount: the email has no dashboard account (it can be invited).
	NoAccount bool
}

func (e *MemberError) Error() string { return e.Message }

// MemberRow is a member with the account's name and email.
type MemberRow struct {
	models.Member
	Name, Email string
	Access      Access
}

// Members lists who the project is shared with.
func (s *Service) Members(ctx context.Context, a *models.Application) ([]MemberRow, error) {
	repo, err := s.membersRepo()
	if err != nil {
		return nil, err
	}
	list, err := repo.Where("application_id", "=", a.ID).Get(ctx)
	if err != nil {
		return nil, err
	}
	users, err := database.Repo[models.User](s.app)
	if err != nil {
		return nil, err
	}
	out := make([]MemberRow, 0, len(list))
	for _, m := range list {
		row := MemberRow{Member: m, Access: MemberAccess(m.Role, m.Grants)}
		if u, err := users.Find(ctx, m.UserID); err == nil {
			row.Name, row.Email = u.Name, u.Email
		}
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Email) < strings.ToLower(out[j].Email) })
	return out, nil
}

// SetMember shares the project with the account of email, or changes what
// that member has. by is who does it, with their access: nobody gives more
// than they have, and a member's access above one's own is not touched.
func (s *Service) SetMember(ctx context.Context, a *models.Application, by int64, byAccess Access, email, roleKey string, grants map[string]Level, only map[string][]string) error {
	role, ok := RoleOf(roleKey)
	if !ok {
		return &MemberError{Field: "role", Message: "Pick a role."}
	}
	users, err := database.Repo[models.User](s.app)
	if err != nil {
		return err
	}
	u, err := users.Where("email", "=", strings.ToLower(strings.TrimSpace(email))).First(ctx)
	if errors.Is(err, orm.ErrNotFound) {
		return &MemberError{Field: "email", Message: "No dashboard account has this email. Ask them to register first.", NoAccount: true}
	}
	if err != nil {
		return err
	}
	if u.ID == a.UserID {
		return &MemberError{Field: "email", Message: "This is the project's owner."}
	}
	enc := EncodeGrantsOnly(role, grants, only)
	want := MemberAccess(role.Key, enc)
	if !byAccess.Covers(want) {
		return &MemberError{Field: "role", Message: "You cannot give more than you have yourself."}
	}
	repo, err := s.membersRepo()
	if err != nil {
		return err
	}
	cur, err := repo.Where("application_id", "=", a.ID).Where("user_id", "=", u.ID).First(ctx)
	switch {
	case errors.Is(err, orm.ErrNotFound):
		return repo.Create(ctx, &models.Member{ApplicationID: a.ID, UserID: u.ID, Role: role.Key, Grants: enc, InvitedBy: &by})
	case err != nil:
		return err
	}
	if !byAccess.Covers(MemberAccess(cur.Role, cur.Grants)) {
		return &MemberError{Field: "email", Message: "This member has more than you: only someone with as much can change it."}
	}
	cur.Role, cur.Grants = role.Key, enc
	return repo.Update(ctx, cur)
}

// RemoveMember ends a membership. A member can always leave (by is the
// member); otherwise by must have at least what the member has.
func (s *Service) RemoveMember(ctx context.Context, a *models.Application, by int64, byAccess Access, memberID int64) error {
	repo, err := s.membersRepo()
	if err != nil {
		return err
	}
	m, err := repo.Where("application_id", "=", a.ID).Where("id", "=", memberID).First(ctx)
	if errors.Is(err, orm.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if m.UserID != by && !byAccess.Covers(MemberAccess(m.Role, m.Grants)) {
		return &MemberError{Field: "member", Message: "This member has more than you: only someone with as much can remove them."}
	}
	return repo.ForceDelete(ctx, m.ID)
}

// OwnerName is the project's owner, for the members' page ("" when the
// account is gone).
func (s *Service) OwnerName(ctx context.Context, a *models.Application) string {
	users, err := database.Repo[models.User](s.app)
	if err != nil {
		return ""
	}
	u, err := users.Find(ctx, a.UserID)
	if err != nil {
		return ""
	}
	if u.Name != "" {
		return u.Name + " (" + u.Email + ")"
	}
	return u.Email
}
