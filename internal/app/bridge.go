package app

func (a *App) Config() Config { return a.cfg }

func (a *App) SchemaVersion() int { return a.schemaV }

func (a *App) SetUserPassword(username, password string) error {
	return a.setUserPassword(username, password)
}

func (a *App) ListTokens() ([]TokenSummary, error) { return a.listTokens() }

func (a *App) CreateToken(name string, scope *string) (CreatedToken, error) {
	return a.createToken(name, scope)
}

func (a *App) RevokeToken(id int64) error { return a.revokeToken(id) }

func (a *App) RevealToken(id int64) (string, error) { return a.revealToken(id) }

func (a *App) SetTokenScope(id int64, scope string) (TokenSummary, error) {
	return a.setTokenScope(id, scope)
}

func (a *App) ExportFile() (ExportFile, error) { return a.buildExport() }

func RunMCPStdio() error { return runMCPStdio() }

func (a *App) RunMaintenance() { a.Maintenance() }
