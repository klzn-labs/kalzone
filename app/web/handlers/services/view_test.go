package services

import (
	"testing"
	"time"

	catalog "github.com/klzn-labs/kalzone/app/catalog/entities"
	deploy "github.com/klzn-labs/kalzone/app/deploy/entities"
	release "github.com/klzn-labs/kalzone/app/release/entities"
	team "github.com/klzn-labs/kalzone/app/team/entities"
	"github.com/klzn-labs/kalzone/app/web"
	"github.com/stretchr/testify/require"
)

var (
	places  = team.Team{ID: "t1", Slug: "places", Name: "Places"}
	reviews = team.Team{ID: "t2", Slug: "reviews", Name: "Reviews"}
	base    = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
)

func status(name string, owner team.Team, releasedHoursAgo, deployedHoursAgo int) web.ServiceStatus {
	st := web.ServiceStatus{Service: catalog.Service{Name: name, Slug: name, OwnerTeamID: owner.ID}}
	if releasedHoursAgo >= 0 {
		st.Releases = []release.Release{{CreatedAt: base.Add(-time.Duration(releasedHoursAgo) * time.Hour)}}
	}
	if deployedHoursAgo >= 0 {
		done := base.Add(-time.Duration(deployedHoursAgo) * time.Hour)
		st.Deploys = []deploy.Deployment{{Status: deploy.StatusSucceeded, FinishedAt: &done}}
	}
	return st
}

func names(rs []Row) []string {
	out := []string{}
	for _, r := range rs {
		out = append(out, r.Service.Name)
	}
	return out
}

func catalogFixture() []web.ServiceStatus {
	broken := status("worker", reviews, 30, 30)
	broken.Problems = []string{"Latest build failed"}
	return []web.ServiceStatus{
		status("api", places, 5, 40),
		status("web", places, 1, 50),
		broken,
		status("importer", reviews, -1, -1),
		status("search", reviews, 20, 2),
	}
}

func sortedNames(sort string) []string {
	statuses := catalogFixture()
	options := teamOptions([]team.Team{places, reviews}, statuses, newView(sort, nil))
	return names(rows(options, statuses, sort))
}

func Test_Rows_SortByAttentionPutsBrokenFirstThenName(t *testing.T) {
	require.Equal(t, []string{"worker", "api", "importer", "search", "web"}, sortedNames(sortAttention))
}

func Test_Rows_SortByReleaseIsNewestFirstAndUnreleasedLast(t *testing.T) {
	require.Equal(t, []string{"web", "api", "search", "worker", "importer"}, sortedNames(sortRelease))
}

func Test_Rows_SortByDeployIsNewestFirstAndNeverDeployedLast(t *testing.T) {
	require.Equal(t, []string{"search", "worker", "api", "web", "importer"}, sortedNames(sortDeploy))
}

func Test_Rows_SortByNameIgnoresTeams(t *testing.T) {
	require.Equal(t, []string{"api", "importer", "search", "web", "worker"}, sortedNames(sortName))
}

func Test_Rows_LeaveOutHiddenTeamsAndCarryTheTeam(t *testing.T) {
	statuses := catalogFixture()
	options := teamOptions([]team.Team{places, reviews}, statuses, newView(sortName, []string{"reviews"}))

	got := rows(options, statuses, sortName)

	require.Equal(t, []string{"api", "web"}, names(got))
	require.Equal(t, places, got[0].Team)
	require.Equal(t, "1 of 2", teamsLabel(options))
}

func Test_TeamOptions_SkipTeamsWithoutServicesAndCountTheRest(t *testing.T) {
	empty := team.Team{ID: "t3", Slug: "empty"}

	got := teamOptions([]team.Team{places, empty}, catalogFixture(), newView("", nil))

	require.Equal(t, []TeamOption{{Team: places, Count: 2, Shown: true}}, got)
	require.Equal(t, "all", teamsLabel(got))
}

func Test_View_RoundTripsThroughItsCookieValue(t *testing.T) {
	v := submittedView(sortDeploy, []string{"places"}, []team.Team{places, reviews, {Slug: "infra"}})

	got := decodeView(v.Encode())

	require.Equal(t, sortDeploy, got.Sort)
	require.Equal(t, map[string]bool{"reviews": true, "infra": true}, got.Hidden)
}

func Test_View_FallsBackToAttentionForAnUnknownSortOrEmptyCookie(t *testing.T) {
	require.Equal(t, sortAttention, decodeView("sort=bogus").Sort)
	require.Equal(t, sortAttention, decodeView("").Sort)
	require.Empty(t, decodeView("").Hidden)
}
