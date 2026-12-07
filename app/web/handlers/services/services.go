package services

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	catalog "github.com/klzn-labs/kalzone/app/catalog/entities"
	deploy "github.com/klzn-labs/kalzone/app/deploy/entities"
	team "github.com/klzn-labs/kalzone/app/team/entities"
	"github.com/klzn-labs/kalzone/app/web"
	"github.com/klzn-labs/kalzone/internal/httpserver"
	"github.com/klzn-labs/kalzone/internal/requestctx"
	"github.com/klzn-labs/kalzone/pkg/actor"
	"github.com/klzn-labs/kalzone/pkg/apperror"
	"github.com/klzn-labs/kalzone/pkg/config"
)

type Services interface {
	List(ctx context.Context, filter catalog.ServiceFilter) ([]catalog.Service, error)
	Create(ctx context.Context, a actor.Actor, n catalog.NewService) (catalog.Service, error)
}

type Teams interface {
	List(ctx context.Context) ([]team.Team, error)
	ListFor(ctx context.Context, a actor.Actor) ([]team.Team, error)
}

type Platform interface {
	Component(ctx context.Context, name string) (deploy.PlatformComponent, error)
}

type listData struct {
	Rows       []Row
	Teams      []TeamOption
	TeamsLabel string
	Sorts      []SortOption
	View       View
	Platform   *deploy.PlatformComponent
	Prod       catalog.Environment
	Catalog    int
	Total      int
	Broken     int
	Deploying  int
}

type newData struct {
	Teams    []team.Team
	Selected string
	CanPick  bool
}

type ServicesHandler struct {
	renderer *web.Renderer
	views    web.Views
	statuses web.Statuses
	services Services
	teams    Teams
	platform Platform
	secure   bool
}

func NewServicesHandler(cfg config.Config, renderer *web.Renderer, views web.Views, statuses web.Statuses, services Services, teams Teams, platform Platform) ServicesHandler {
	return ServicesHandler{renderer: renderer, views: views, statuses: statuses, services: services, teams: teams, platform: platform, secure: cfg.SecureCookies()}
}

func (h ServicesHandler) List(c *gin.Context) {
	if c.Query("view") != "" {
		h.saveView(c)
		return
	}
	raw, _ := c.Cookie(viewCookie)
	d, err := h.list(c.Request.Context(), requestctx.ActorFrom(c), decodeView(raw))
	if err != nil {
		web.ErrorPage(c, h.renderer, err)
		return
	}
	h.renderer.Render(c, http.StatusOK, "services", web.Page{Title: "Services", Nav: "services", Data: d})
}

func (h ServicesHandler) saveView(c *gin.Context) {
	teams, err := h.teams.ListFor(c.Request.Context(), requestctx.ActorFrom(c))
	if err != nil {
		web.ErrorPage(c, h.renderer, err)
		return
	}
	v := submittedView(c.Query("sort"), c.QueryArray("team"), teams)
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(viewCookie, v.Encode(), viewMaxAge, "/services", "", h.secure, true)
	c.Redirect(http.StatusSeeOther, "/services")
}

func (h ServicesHandler) list(ctx context.Context, a actor.Actor, v View) (listData, error) {
	d, services, err := h.catalog(ctx, a)
	if err != nil {
		return listData{}, err
	}
	statuses, err := h.statuses.Now(ctx, a, services, d.Prod.Slug)
	if err != nil {
		return listData{}, err
	}
	teams, err := h.teams.ListFor(ctx, a)
	d.View, d.Sorts, d.Catalog = v, sortOptions, len(statuses)
	d.Teams = teamOptions(teams, statuses, v)
	d.TeamsLabel, d.Rows = teamsLabel(d.Teams), rows(d.Teams, statuses, v.Sort)
	d.Total = len(d.Rows)
	d.Broken, d.Deploying = counts(d.Rows)
	return d, err
}

func (h ServicesHandler) catalog(ctx context.Context, a actor.Actor) (listData, []catalog.Service, error) {
	all, err := h.services.List(ctx, catalog.ServiceFilter{})
	if err != nil {
		return listData{}, nil, err
	}
	envs, err := h.views.Environments(ctx)
	if err != nil {
		return listData{}, nil, err
	}
	prod, _ := web.ProdEnvironment(envs)
	platform, err := h.controlPlane(ctx, a)
	return listData{Prod: prod, Platform: platform}, visible(a, all), err
}

func visible(a actor.Actor, all []catalog.Service) []catalog.Service {
	shown := []catalog.Service{}
	for _, s := range all {
		if a.Sees(s.OwnerTeamID) {
			shown = append(shown, s)
		}
	}
	return shown
}

func counts(rows []Row) (int, int) {
	broken, deploying := 0, 0
	for _, st := range rows {
		if st.Broken() {
			broken++
		}
		if st.Running() != nil {
			deploying++
		}
	}
	return broken, deploying
}

func (h ServicesHandler) controlPlane(ctx context.Context, a actor.Actor) (*deploy.PlatformComponent, error) {
	if !a.Admin {
		return nil, nil
	}
	c, err := h.platform.Component(ctx, deploy.PlatformControlPlane)
	if apperror.CodeOf(err) == apperror.CodeNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (h ServicesHandler) New(c *gin.Context) {
	a := requestctx.ActorFrom(c)
	teams, err := h.selectableTeams(c.Request.Context(), a)
	if err != nil {
		web.ErrorPage(c, h.renderer, err)
		return
	}
	d := newData{Teams: teams, Selected: c.Query("team"), CanPick: len(teams) > 0}
	h.renderer.Render(c, http.StatusOK, "service_new", web.Page{Title: "New service", Nav: "services", Data: d})
}

func (h ServicesHandler) selectableTeams(ctx context.Context, a actor.Actor) ([]team.Team, error) {
	if a.Admin {
		return h.teams.List(ctx)
	}
	mine, err := h.views.MyTeams(ctx, a.UserID)
	teams := make([]team.Team, 0, len(mine))
	for _, t := range mine {
		teams = append(teams, t.Team)
	}
	return teams, err
}

func (h ServicesHandler) Create(c *gin.Context) {
	service, err := h.services.Create(c.Request.Context(), requestctx.ActorFrom(c), catalog.NewService{
		Slug: c.PostForm("slug"), Name: c.PostForm("name"), Description: c.PostForm("description"),
		OwnerTeam: c.PostForm("team"), GitHubRepo: c.PostForm("github_repo"), ImageRepository: c.PostForm("image_repository"),
	})
	if err != nil {
		web.Fail(c, err)
		return
	}
	web.Done(c, "/services/"+service.Slug, "Service "+service.Name+" created")
}

func RegisterServicesRoutes(routes httpserver.Web, h ServicesHandler) {
	routes.GET("/services", h.List)
	routes.GET("/services/new", h.New)
	routes.POST("/services", h.Create)
}
