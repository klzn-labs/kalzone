package services

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	team "github.com/klzn-labs/kalzone/app/team/entities"
	"github.com/klzn-labs/kalzone/app/web"
)

const (
	viewCookie    = "kalzone-services-view"
	viewMaxAge    = 365 * 24 * 60 * 60
	sortAttention = "attention"
	sortRelease   = "release"
	sortDeploy    = "deploy"
	sortName      = "name"
)

type SortOption struct {
	Key   string
	Label string
}

var sortOptions = []SortOption{
	{Key: sortAttention, Label: "Needs attention first"},
	{Key: sortRelease, Label: "Latest release"},
	{Key: sortDeploy, Label: "Latest deploy"},
	{Key: sortName, Label: "Name"},
}

type View struct {
	Sort   string
	Hidden map[string]bool
}

type Row struct {
	web.ServiceStatus
	Team team.Team
}

type TeamOption struct {
	Team  team.Team
	Count int
	Shown bool
}

func newView(sort string, hidden []string) View {
	v := View{Sort: sortAttention, Hidden: map[string]bool{}}
	if slices.ContainsFunc(sortOptions, func(o SortOption) bool { return o.Key == sort }) {
		v.Sort = sort
	}
	for _, slug := range hidden {
		v.Hidden[slug] = true
	}
	return v
}

func decodeView(raw string) View {
	q, _ := url.ParseQuery(raw)
	return newView(q.Get("sort"), q["hide"])
}

func submittedView(sort string, shown []string, teams []team.Team) View {
	hidden := []string{}
	for _, t := range teams {
		if !slices.Contains(shown, t.Slug) {
			hidden = append(hidden, t.Slug)
		}
	}
	return newView(sort, hidden)
}

func (v View) Encode() string {
	q := url.Values{"sort": {v.Sort}}
	for slug := range v.Hidden {
		q.Add("hide", slug)
	}
	slices.Sort(q["hide"])
	return q.Encode()
}

func teamOptions(teams []team.Team, statuses []web.ServiceStatus, v View) []TeamOption {
	options := []TeamOption{}
	for _, t := range teams {
		count := countOwned(t, statuses)
		if count > 0 {
			options = append(options, TeamOption{Team: t, Count: count, Shown: !v.Hidden[t.Slug]})
		}
	}
	return options
}

func countOwned(t team.Team, statuses []web.ServiceStatus) int {
	count := 0
	for _, st := range statuses {
		if st.Service.OwnerTeamID == t.ID {
			count++
		}
	}
	return count
}

func teamsLabel(options []TeamOption) string {
	shown := 0
	for _, o := range options {
		if o.Shown {
			shown++
		}
	}
	if shown == len(options) {
		return "all"
	}
	return strconv.Itoa(shown) + " of " + strconv.Itoa(len(options))
}

func rows(options []TeamOption, statuses []web.ServiceStatus, sort string) []Row {
	result := []Row{}
	for _, o := range options {
		result = append(result, ownedRows(o, statuses)...)
	}
	order := orders[sort]
	slices.SortStableFunc(result, func(a, b Row) int {
		return cmpOr(order(a, b), byName(a, b))
	})
	return result
}

func ownedRows(o TeamOption, statuses []web.ServiceStatus) []Row {
	if !o.Shown {
		return nil
	}
	owned := []Row{}
	for _, st := range statuses {
		if st.Service.OwnerTeamID == o.Team.ID {
			owned = append(owned, Row{ServiceStatus: st, Team: o.Team})
		}
	}
	return owned
}

var orders = map[string]func(a, b Row) int{
	sortAttention: byAttention,
	sortRelease:   newestFirst(releasedAt),
	sortDeploy:    newestFirst(deployedAt),
	sortName:      byName,
}

func cmpOr(first, second int) int {
	if first != 0 {
		return first
	}
	return second
}

func byName(a, b Row) int {
	return strings.Compare(a.Service.Name, b.Service.Name)
}

func byAttention(a, b Row) int {
	if a.Broken() == b.Broken() {
		return 0
	}
	if a.Broken() {
		return -1
	}
	return 1
}

func newestFirst(at func(Row) time.Time) func(a, b Row) int {
	return func(a, b Row) int { return at(b).Compare(at(a)) }
}

func releasedAt(r Row) time.Time {
	if latest := r.Latest(); latest != nil {
		return latest.CreatedAt
	}
	return time.Time{}
}

func deployedAt(r Row) time.Time {
	live := r.Live()
	if live == nil || live.FinishedAt == nil {
		return time.Time{}
	}
	return *live.FinishedAt
}
