package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/api/handlers/management"
)

// registerManagementV8Routes defines the v8 contract independently of v0.
// Configuration paths mirror the v8 YAML tree; operational routes use its groups.
func (s *Server) registerManagementV8Routes() {
	const prefix = "/v8/management"
	s.engine.GET(prefix+"/oauth/callback", s.managementAvailabilityMiddleware(), s.mgmt.GetOAuthCallbackV8)
	s.engine.POST(prefix+"/oauth/callback", s.managementAvailabilityMiddleware(), s.mgmt.PostOAuthCallbackV8)

	v8 := s.engine.Group(prefix)
	v8.Use(s.managementAvailabilityMiddleware(), s.mgmt.Middleware(), func(c *gin.Context) {
		c.Set(management.ConfigV8ContextKey, true)
	})
	v8.GET("/config", s.mgmt.ConfigV8)
	v8.PUT("/config", s.mgmt.ConfigV8)
	v8.PATCH("/config", s.mgmt.ConfigV8)
	v8.GET("/config.yaml", s.mgmt.ConfigV8)
	v8.PUT("/config.yaml", s.mgmt.ConfigV8)
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		v8.Handle(method, "/config/*path", s.mgmt.ConfigV8)
	}

	v8.GET("/server/server-id", s.mgmt.GetServerID)
	v8.GET("/server/latest-version", s.mgmt.GetLatestVersion)
	v8.POST("/requests/api-call", s.mgmt.APICall)
	v8.POST("/routing/cooldown/reset", s.mgmt.ResetQuota)
	v8.GET("/routing/model-definitions/:channel", s.mgmt.GetStaticModelDefinitions)
	v8.POST("/routing/model-definitions/refresh", s.mgmt.RefreshModelDefinitions)
	v8.POST("/models/refresh", s.mgmt.RefreshModelDefinitions)

	v8.GET("/observability/logs", s.mgmt.GetLogs)
	v8.DELETE("/observability/logs", s.mgmt.DeleteLogs)
	v8.GET("/observability/logs/errors", s.mgmt.GetRequestErrorLogs)
	v8.GET("/observability/logs/errors/:name", s.mgmt.DownloadRequestErrorLog)
	v8.GET("/observability/logs/requests/:id", s.mgmt.GetRequestLogByID)
	v8.GET("/observability/usage/api-keys", s.mgmt.GetAPIKeyUsage)
	v8.GET("/observability/usage/queue", s.mgmt.GetUsageQueue)
	v8.GET("/observability/requests/in-flight", s.mgmt.GetInFlightRequests)

	v8.GET("/credentials", s.mgmt.ListAuthFiles)
	v8.POST("/credentials", s.mgmt.UploadAuthFileV8)
	v8.DELETE("/credentials", s.mgmt.DeleteAuthFileV8)
	v8.GET("/credentials/models", s.mgmt.GetAuthFileModels)
	v8.GET("/credentials/download", s.mgmt.DownloadAuthFile)
	v8.PATCH("/credentials/status", s.mgmt.PatchAuthFileStatus)
	v8.PATCH("/credentials/fields", s.mgmt.PatchAuthFileFields)
	v8.POST("/credentials/refresh", s.mgmt.RefreshAuthFiles)
	v8.POST("/credentials/verify", s.mgmt.VerifyAuthFileV8)
	v8.POST("/oauth/import", s.mgmt.ImportOAuthV8)
	v8.GET("/oauth/auth-url", s.mgmt.StartOAuthV8)
	v8.POST("/oauth/auth-url", s.mgmt.StartOAuthV8)
	v8.POST("/oauth/siwc/bind", s.mgmt.StartSIWCBind)
	v8.GET("/oauth/siwc/status", s.mgmt.GetSIWCStatus)
	v8.GET("/credentials/siwc/status", s.mgmt.GetSIWCStatus)
	v8.GET("/oauth/status", s.mgmt.GetAuthStatus)
	v8.DELETE("/oauth/session", s.mgmt.CancelAuthSession)

	v8.GET("/onehub/client-keys", s.mgmt.ListOneHubClientKeys)
	v8.POST("/onehub/client-keys", s.mgmt.CreateOneHubClientKey)
	v8.PATCH("/onehub/client-keys/:id", s.mgmt.PatchOneHubClientKey)
	v8.DELETE("/onehub/client-keys/:id", s.mgmt.DeleteOneHubClientKey)
	v8.POST("/onehub/client-keys/:id/reset-usage", s.mgmt.ResetOneHubClientKeyUsage)
	v8.GET("/onehub/models", s.mgmt.ListOneHubModels)
	v8.POST("/onehub/models/test", s.oneHubTestModel)
	v8.GET("/onehub/models/health", s.oneHubGetModelsHealth)
	v8.POST("/onehub/models/health/scan", s.oneHubScanModelsHealth)
	v8.POST("/onehub/models/health/stop", s.oneHubStopModelsHealthScan)
	v8.POST("/onehub/models/health/block", s.oneHubBlockModel)
	v8.POST("/onehub/models/health/prune", s.mgmt.PruneOneHubUnhealthyModels)
	v8.GET("/onehub/account-alerts", s.mgmt.ListOneHubAccountAlerts)
	v8.GET("/onehub/quota", s.mgmt.ListOneHubQuota)
	v8.POST("/onehub/quota/check", s.mgmt.CheckOneHubQuota)
	v8.POST("/onehub/account-alerts/:auth_index/retry", s.mgmt.RetryOneHubAccountAlert)
	v8.DELETE("/onehub/account-alerts/:auth_index", s.mgmt.DismissOneHubAccountAlert)
	v8.GET("/onehub/telemetry/flow", s.mgmt.GetOneHubTelemetryFlow)
	v8.GET("/onehub/optimizer", s.mgmt.GetOneHubOptimizer)
	v8.PUT("/onehub/optimizer", s.mgmt.PutOneHubOptimizer)
	v8.POST("/onehub/optimizer/auto-combos", s.mgmt.SyncOneHubAutoCombos)
	v8.POST("/onehub/optimizer/cache/clear", s.mgmt.ClearOneHubOptimizerCache)
	v8.GET("/onehub/local-runtimes", s.mgmt.ScanOneHubLocalRuntimes)
	v8.GET("/onehub/data/status", s.mgmt.GetOneHubBackupStatus)
	v8.GET("/onehub/data/cloud-seed", s.mgmt.ExportOneHubCloudSeed)
	v8.GET("/onehub/data/export", s.mgmt.ExportOneHubData)
	v8.GET("/onehub/data/export.zip", s.mgmt.ExportOneHubZip)
	v8.GET("/onehub/data/export.yaml", s.mgmt.ExportOneHubYAML)
	v8.GET("/onehub/data/export.db", s.mgmt.ExportOneHubSQLite)
	v8.POST("/onehub/data/preview", s.mgmt.PreviewOneHubImport)
	v8.POST("/onehub/data/import", s.mgmt.ImportOneHubData)

	v8.GET("/plugins", s.mgmt.ListPlugins)
	v8.DELETE("/plugins/:id", s.mgmt.DeletePlugin)
	v8.GET("/plugins/store", s.mgmt.ListPluginStore)
	v8.POST("/plugins/store/:id/install", s.mgmt.InstallPluginFromStore)
	v8.GET("/plugins/:id/quota", s.mgmt.GetPluginQuota)
	v8.POST("/plugins/:id/quota", s.mgmt.FetchPluginQuota)
	v8.DELETE("/plugins/:id/quota", s.mgmt.ResetPluginQuota)
}
