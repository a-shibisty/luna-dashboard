package apps

import (
	"context"
	"errors"
	"sort"
	"strings"

	database "fullstack-orm"
	"orm"

	"luna-dashboard/app/models"
)

// A team owns projects together. Its owners and admins have in the team's
// projects what a project's owner has; a plain member has the role the
// team gives them (ProjectRole) in every one of them. A project is put
// into a team by its own owner, and still has that one owner.
const (
	TeamOwner  = "owner"
	TeamAdmin  = "admin"
	TeamMember = "member"
)

// MaxTeams is how many teams one account may make.
const MaxTeams = 20

// TeamRoles are the roles of a team, the highest first.
var TeamRoles = []string{TeamOwner, TeamAdmin, TeamMember}

func (s *Service) teamsRepo() (*orm.Repository[models.Team], error) {
	return database.Repo[models.Team](s.app)
}

// teamMember is the user's membership of a team (nil: none).
func (s *Service) teamMember(ctx context.Context, userID, teamID int64) (*models.TeamMember, error) {
	repo, err := s.teamMembersRepo()
	if err != nil {
		return nil, err
	}
	m, err := repo.Where("team_id", "=", teamID).Where("user_id", "=", userID).First(ctx)
	if errors.Is(err, orm.ErrNotFound) {
		return nil, nil
	}
	return m, err
}

// TeamRow is a team in the list of one's teams.
type TeamRow struct {
	models.Team
	Role     string // the person's own
	Members  int
	Projects int
}

// TeamsOf lists the teams the user is in, by name.
func (s *Service) TeamsOf(ctx context.Context, userID int64) ([]TeamRow, error) {
	tm, err := s.teamMembersRepo()
	if err != nil {
		return nil, err
	}
	teams, err := s.teamsRepo()
	if err != nil {
		return nil, err
	}
	projects, err := s.appsRepo()
	if err != nil {
		return nil, err
	}
	mine, err := tm.Where("user_id", "=", userID).Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]TeamRow, 0, len(mine))
	for _, m := range mine {
		t, err := teams.Find(ctx, m.TeamID)
		if errors.Is(err, orm.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		row := TeamRow{Team: *t, Role: m.Role}
		n, err := tm.Where("team_id", "=", t.ID).Count(ctx)
		if err != nil {
			return nil, err
		}
		p, err := projects.Where("team_id", "=", t.ID).Count(ctx)
		if err != nil {
			return nil, err
		}
		row.Members, row.Projects = int(n), int(p)
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

func teamName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 100 {
		return "", &MemberError{Field: "name", Message: "Give the team a name of at most 100 characters."}
	}
	return name, nil
}

// CreateTeam makes a team with the user as its owner.
func (s *Service) CreateTeam(ctx context.Context, userID int64, name string) (*models.Team, error) {
	name, err := teamName(name)
	if err != nil {
		return nil, err
	}
	tm, err := s.teamMembersRepo()
	if err != nil {
		return nil, err
	}
	owned, err := tm.Where("user_id", "=", userID).Where("role", "=", TeamOwner).Count(ctx)
	if err != nil {
		return nil, err
	}
	if owned >= MaxTeams {
		return nil, &MemberError{Field: "name", Message: "You have as many teams as one account may make."}
	}
	teams, err := s.teamsRepo()
	if err != nil {
		return nil, err
	}
	t := &models.Team{PublicID: newUUID(), Name: name}
	if err := teams.Create(ctx, t); err != nil {
		return nil, err
	}
	if err := tm.Create(ctx, &models.TeamMember{TeamID: t.ID, UserID: userID, Role: TeamOwner, ProjectRole: "admin"}); err != nil {
		_ = teams.Delete(ctx, t.ID)
		return nil, err
	}
	return t, nil
}

// Team returns a team the user is in, and their role in it; ErrNotFound
// for a team one is not in (it is not there for them).
func (s *Service) Team(ctx context.Context, userID int64, publicID string) (*models.Team, string, error) {
	if !validUUID(publicID) {
		return nil, "", ErrNotFound
	}
	teams, err := s.teamsRepo()
	if err != nil {
		return nil, "", err
	}
	t, err := teams.Where("public_id", "=", publicID).First(ctx)
	if errors.Is(err, orm.ErrNotFound) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	m, err := s.teamMember(ctx, userID, t.ID)
	if err != nil {
		return nil, "", err
	}
	if m == nil {
		return nil, "", ErrNotFound
	}
	return t, m.Role, nil
}

// RenameTeam gives the team another name (its owners and admins).
func (s *Service) RenameTeam(ctx context.Context, t *models.Team, role, name string) error {
	if role != TeamOwner && role != TeamAdmin {
		return ErrNotFound
	}
	name, err := teamName(name)
	if err != nil {
		return err
	}
	teams, err := s.teamsRepo()
	if err != nil {
		return err
	}
	t.Name = name
	return teams.Update(ctx, t)
}

// DeleteTeam ends the team (an owner's): its projects stay their owners',
// the team's members lose what the team gave them.
func (s *Service) DeleteTeam(ctx context.Context, t *models.Team, role string) error {
	if role != TeamOwner {
		return ErrNotFound
	}
	teams, err := s.teamsRepo()
	if err != nil {
		return err
	}
	return teams.Delete(ctx, t.ID)
}

// TeamMemberRow is a member of a team with the account's name and email.
type TeamMemberRow struct {
	models.TeamMember
	Name, Email string
}

// TeamMembers lists the team's people: owners, admins, then members.
func (s *Service) TeamMembers(ctx context.Context, t *models.Team) ([]TeamMemberRow, error) {
	tm, err := s.teamMembersRepo()
	if err != nil {
		return nil, err
	}
	users, err := database.Repo[models.User](s.app)
	if err != nil {
		return nil, err
	}
	list, err := tm.Where("team_id", "=", t.ID).Get(ctx)
	if err != nil {
		return nil, err
	}
	rank := map[string]int{TeamOwner: 0, TeamAdmin: 1, TeamMember: 2}
	out := make([]TeamMemberRow, 0, len(list))
	for _, m := range list {
		row := TeamMemberRow{TeamMember: m}
		if u, err := users.Find(ctx, m.UserID); err == nil {
			row.Name, row.Email = u.Name, u.Email
		}
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if rank[out[i].Role] != rank[out[j].Role] {
			return rank[out[i].Role] < rank[out[j].Role]
		}
		return strings.ToLower(out[i].Email) < strings.ToLower(out[j].Email)
	})
	return out, nil
}

func (s *Service) teamOwners(ctx context.Context, teamID int64) (int64, error) {
	tm, err := s.teamMembersRepo()
	if err != nil {
		return 0, err
	}
	return tm.Where("team_id", "=", teamID).Where("role", "=", TeamOwner).Count(ctx)
}

// SetTeamMember adds an account to the team or changes a member. An owner
// sets any role; an admin adds and changes plain members only. The last
// owner stays an owner.
func (s *Service) SetTeamMember(ctx context.Context, t *models.Team, byRole, email, role, projectRole string) error {
	if byRole != TeamOwner && byRole != TeamAdmin {
		return ErrNotFound
	}
	if role != TeamOwner && role != TeamAdmin && role != TeamMember {
		return &MemberError{Field: "role", Message: "Pick a role."}
	}
	if role != TeamMember {
		projectRole = "admin" // not used: owners and admins have everything
	} else if _, ok := RoleOf(projectRole); !ok {
		return &MemberError{Field: "project_role", Message: "Pick a role."}
	}
	if byRole == TeamAdmin && role != TeamMember {
		return &MemberError{Field: "role", Message: "Only an owner of the team makes owners and admins."}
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
	tm, err := s.teamMembersRepo()
	if err != nil {
		return err
	}
	cur, err := s.teamMember(ctx, u.ID, t.ID)
	if err != nil {
		return err
	}
	if cur == nil {
		return tm.Create(ctx, &models.TeamMember{TeamID: t.ID, UserID: u.ID, Role: role, ProjectRole: projectRole})
	}
	if byRole == TeamAdmin && cur.Role != TeamMember {
		return &MemberError{Field: "email", Message: "Only an owner of the team changes its owners and admins."}
	}
	if cur.Role == TeamOwner && role != TeamOwner {
		n, err := s.teamOwners(ctx, t.ID)
		if err != nil {
			return err
		}
		if n <= 1 {
			return &MemberError{Field: "role", Message: "A team keeps at least one owner: make someone else an owner first."}
		}
	}
	cur.Role, cur.ProjectRole = role, projectRole
	return tm.Update(ctx, cur)
}

// RemoveTeamMember takes a person out of the team. Anyone may leave (by
// is the member), except the last owner; an owner removes anyone else, an
// admin plain members.
func (s *Service) RemoveTeamMember(ctx context.Context, t *models.Team, by int64, byRole string, memberID int64) error {
	tm, err := s.teamMembersRepo()
	if err != nil {
		return err
	}
	m, err := tm.Where("team_id", "=", t.ID).Where("id", "=", memberID).First(ctx)
	if errors.Is(err, orm.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	switch {
	case m.UserID == by:
	case byRole == TeamOwner:
	case byRole == TeamAdmin && m.Role == TeamMember:
	case byRole == TeamAdmin:
		return &MemberError{Field: "member", Message: "Only an owner of the team changes its owners and admins."}
	default:
		return ErrNotFound
	}
	if m.Role == TeamOwner {
		n, err := s.teamOwners(ctx, t.ID)
		if err != nil {
			return err
		}
		if n <= 1 {
			return &MemberError{Field: "member", Message: "A team keeps at least one owner: make someone else an owner first."}
		}
	}
	return tm.Delete(ctx, m.ID)
}

// TeamProject is a project of a team with its owner's name.
type TeamProject struct {
	models.Application
	Owner string
	Mine  bool // the asking person's own project
}

// TeamProjects lists the team's projects, by name.
func (s *Service) TeamProjects(ctx context.Context, t *models.Team, userID int64) ([]TeamProject, error) {
	repo, err := s.appsRepo()
	if err != nil {
		return nil, err
	}
	list, err := repo.Where("team_id", "=", t.ID).Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]TeamProject, 0, len(list))
	for _, a := range list {
		a := a
		out = append(out, TeamProject{Application: a, Owner: s.OwnerName(ctx, &a), Mine: a.UserID == userID})
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

// Teamless lists the user's own projects that are in no team: the ones
// they can put into one.
func (s *Service) Teamless(ctx context.Context, userID int64) ([]models.Application, error) {
	repo, err := s.appsRepo()
	if err != nil {
		return nil, err
	}
	own, err := repo.Where("user_id", "=", userID).OrderByDesc("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	out := own[:0:0]
	for _, a := range own {
		if a.TeamID == nil {
			out = append(out, a)
		}
	}
	return out, nil
}

// AddTeamProject puts one's own project into the team: its owners and
// admins then have in it what its owner has, so only the project's owner
// does this, and only into a team they run.
func (s *Service) AddTeamProject(ctx context.Context, t *models.Team, userID int64, role, projectID string) error {
	if role != TeamOwner && role != TeamAdmin {
		return ErrNotFound
	}
	a, err := s.AppOf(ctx, userID, projectID)
	if err != nil {
		return err // ErrNotFound for a project that is not one's own
	}
	if a.TeamID != nil && *a.TeamID != t.ID {
		return &MemberError{Field: "project", Message: "This project is in another team: take it out of that one first."}
	}
	repo, err := s.appsRepo()
	if err != nil {
		return err
	}
	a.TeamID = &t.ID
	if err := repo.Update(ctx, a); err != nil {
		return err
	}
	s.Audit(ctx, a, userID, AuditTeamAdded, t.Name, "")
	return nil
}

// RemoveTeamProject takes a project out of the team: its owner, or an
// owner of the team.
func (s *Service) RemoveTeamProject(ctx context.Context, t *models.Team, userID int64, role, projectID string) error {
	if !validUUID(projectID) {
		return ErrNotFound
	}
	repo, err := s.appsRepo()
	if err != nil {
		return err
	}
	a, err := repo.Where("public_id", "=", projectID).First(ctx)
	if errors.Is(err, orm.ErrNotFound) || (err == nil && (a.TeamID == nil || *a.TeamID != t.ID)) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if a.UserID != userID && role != TeamOwner {
		return ErrNotFound
	}
	a.TeamID = nil
	if err := repo.Update(ctx, a); err != nil {
		return err
	}
	s.Audit(ctx, a, userID, AuditTeamRemoved, t.Name, "")
	return nil
}

// Transfer hands the project over to one of its members: they become its
// one owner, and who owned it stays in it as an Admin member. Only the
// owner does this (not a team's admin, who has the owner's rights but is
// not the owner), and only to someone who is a member already: nobody
// gets a project they never agreed to be in.
func (s *Service) Transfer(ctx context.Context, a *models.Application, by int64, memberID int64, typedName string) error {
	if a.UserID != by {
		return ErrNotFound
	}
	if strings.TrimSpace(typedName) != a.Name {
		return &MemberError{Field: "confirm", Message: "Type the project's name exactly, to confirm."}
	}
	repo, err := s.membersRepo()
	if err != nil {
		return err
	}
	m, err := repo.Where("application_id", "=", a.ID).Where("id", "=", memberID).First(ctx)
	if errors.Is(err, orm.ErrNotFound) {
		return &MemberError{Field: "member", Message: "Pick one of the project's members."}
	}
	if err != nil {
		return err
	}
	users, err := database.Repo[models.User](s.app)
	if err != nil {
		return err
	}
	if u, err := users.Find(ctx, m.UserID); errors.Is(err, orm.ErrNotFound) || (err == nil && u.Blocked()) {
		return &MemberError{Field: "member", Message: "This account cannot take a project now."}
	} else if err != nil {
		return err
	}
	projects, err := s.appsRepo()
	if err != nil {
		return err
	}
	old := a.UserID
	a.UserID = m.UserID
	if err := projects.Update(ctx, a); err != nil {
		a.UserID = old
		return err
	}
	// The new owner needs no membership; the old one gets one.
	if err := repo.Delete(ctx, m.ID); err != nil {
		return err
	}
	role, _ := RoleOf("admin")
	to := a.UserID
	return repo.Create(ctx, &models.Member{ApplicationID: a.ID, UserID: old, Role: role.Key, Grants: EncodeGrants(role, nil), InvitedBy: &to})
}
