package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

type HealthOutput struct {
	Status int `json:"-"`
	Body   struct {
		Status  string `json:"status" enum:"ok,degraded"`
		Version string `json:"version"`
		Typst   string `json:"typst,omitempty" doc:"Renderer version"`
	}
}

func registerSystem(api huma.API, d Deps) {
	huma.Register(api, public(huma.Operation{
		OperationID: "getHealth",
		Method:      http.MethodGet,
		Path:        "/api/v1/health",
		Summary:     "Health check",
		Tags:        []string{"System"},
	}), func(ctx context.Context, _ *struct{}) (*HealthOutput, error) {
		out := &HealthOutput{}
		out.Body.Version = Version
		out.Body.Status = "ok"
		if d.Renderer == nil {
			out.Body.Status = "degraded"
		} else {
			out.Body.Typst = d.Renderer.Version()
		}
		if d.DB == nil || d.DB.Ping(ctx) != nil {
			out.Body.Status = "degraded"
		}
		out.Status = healthStatus(out.Body.Status == "ok")
		return out, nil
	})
}
