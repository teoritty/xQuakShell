package main

import (
	"context"
	"encoding/json"
	"net/http"

	"xquakshell/internal/pkg/safego"
	presentation "xquakshell/internal/presentation/wails"
)

// App is the main application struct bound to Wails.
// It delegates all operations to the AppAPI from the presentation layer.
type App struct {
	ctx     context.Context
	api     *presentation.AppAPI
	plugins *pluginRuntime
}

// reqCtx mirrors AppAPI.reqCtx for the facade's own callbacks. Wails hands the
// app context to startup, and the grant callbacks below are user actions that
// should stop when the app does; before startup runs there is nothing to
// inherit, which is what the nil branch covers.
func (a *App) reqCtx() context.Context {
	if a == nil || a.ctx == nil {
		return context.Background()
	}
	return a.ctx
}

func (a *App) grantPluginMultiSessionAccess(pluginID string) error {
	if a.plugins == nil {
		return nil
	}
	return a.plugins.grantMultiSessionAccess(a.reqCtx(), pluginID)
}

func (a *App) grantPluginSecretAccess(pluginID string) error {
	if a.plugins == nil {
		return nil
	}
	return a.plugins.grantSecretAccess(a.reqCtx(), pluginID)
}

func (a *App) grantPluginAuthProviderAccess(pluginID string) error {
	if a.plugins == nil {
		return nil
	}
	return a.plugins.grantAuthProviderAccess(a.reqCtx(), pluginID)
}

func (a *App) grantPluginTunnelProviderAccess(pluginID string) error {
	if a.plugins == nil {
		return nil
	}
	return a.plugins.grantTunnelProviderAccess(a.reqCtx(), pluginID)
}

func (a *App) grantPluginArbitraryNetworkAccess(pluginID string) error {
	if a.plugins == nil {
		return nil
	}
	return a.plugins.grantArbitraryNetworkAccess(a.reqCtx(), pluginID)
}

func (a *App) pluginAssetHandler() http.Handler {
	if a.plugins == nil {
		return nil
	}
	return a.plugins.assetHandler()
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.api.SetContext(ctx)
	a.api.SetPluginVaultGrant(a.grantPluginSecretAccess)
	a.api.SetPluginAuthGrant(a.grantPluginAuthProviderAccess)
	a.api.SetPluginTunnelGrant(a.grantPluginTunnelProviderAccess)
	a.api.SetPluginMultiSessionGrant(a.grantPluginMultiSessionAccess)
	a.api.SetPluginArbitraryNetworkGrant(a.grantPluginArbitraryNetworkAccess)
	if a.plugins != nil && a.plugins.manager != nil {
		safego.GoNamed("plugin.startupActivate", func() {
			a.plugins.manager.ActivateStartupPlugins(ctx)
		})
		a.plugins.manager.SetStateChangeHandler(a.api.EmitPluginStateChanged)
	}
}

func (a *App) shutdown(_ context.Context) {
	if a.plugins != nil {
		a.plugins.shutdown()
	}
	a.api.Shutdown()
}

// --- Wails-bound methods (delegated to AppAPI) ---

func (a *App) VaultExists() bool {
	return a.api.VaultExists()
}

func (a *App) CreateVault(masterPassword string) (presentation.RecoveryKeyDTO, error) {
	return a.api.CreateVault(masterPassword)
}

func (a *App) UnlockVault(credential string) (presentation.UnlockResultDTO, error) {
	return a.api.UnlockVault(credential)
}

func (a *App) IssueRecoveryKey(masterPassword string) (presentation.RecoveryKeyDTO, error) {
	return a.api.IssueRecoveryKey(masterPassword)
}

func (a *App) ChangeMasterPassword(current, next string) (presentation.RecoveryKeyDTO, error) {
	return a.api.ChangeMasterPassword(current, next)
}

func (a *App) CompleteRecoveryReset(newPassword string) (presentation.RecoveryKeyDTO, error) {
	return a.api.CompleteRecoveryReset(newPassword)
}

func (a *App) AcknowledgeRecoveryKey() {
	a.api.AcknowledgeRecoveryKey()
}

func (a *App) HasRecoveryKey() bool {
	return a.api.HasRecoveryKey()
}

func (a *App) SaveRecoveryKeyFile() (bool, error) {
	return a.api.SaveRecoveryKeyFile()
}

func (a *App) LockVault() {
	a.api.LockVault()
}

func (a *App) IsVaultUnlocked() bool {
	return a.api.IsVaultUnlocked()
}

func (a *App) GetFolders() ([]presentation.FolderDTO, error) {
	return a.api.GetFolders()
}

func (a *App) SaveFolder(dto presentation.FolderDTO) (presentation.FolderDTO, error) {
	return a.api.SaveFolder(dto)
}

func (a *App) DeleteFolder(id string) error {
	return a.api.DeleteFolder(id)
}

func (a *App) GetAllConnections() ([]presentation.ConnectionDTO, error) {
	return a.api.GetAllConnections()
}

func (a *App) SaveConnection(dto presentation.ConnectionDTO) (presentation.ConnectionDTO, error) {
	return a.api.SaveConnection(dto)
}

func (a *App) DuplicateConnection(id, name string) (presentation.ConnectionDTO, error) {
	return a.api.DuplicateConnection(id, name)
}

func (a *App) DeleteConnection(id string) error {
	return a.api.DeleteConnection(id)
}

func (a *App) MoveConnections(connectionIDs []string, targetFolderID string) error {
	return a.api.MoveConnections(connectionIDs, targetFolderID)
}

func (a *App) MoveFolder(folderID, targetParentID string) error {
	return a.api.MoveFolder(folderID, targetParentID)
}

func (a *App) ReorderConnections(connectionIDs []string, folderID string) error {
	return a.api.ReorderConnections(connectionIDs, folderID)
}

func (a *App) ReorderFolders(folderIDs []string, parentID string) error {
	return a.api.ReorderFolders(folderIDs, parentID)
}

func (a *App) ImportPassword(password, label string) (string, error) {
	return a.api.ImportPassword(password, label)
}

func (a *App) DeletePassword(id string) error {
	return a.api.DeletePassword(id)
}

func (a *App) ResolveHostKey(sessionID, action string) error {
	return a.api.ResolveHostKey(sessionID, action)
}

func (a *App) ResolvePassphrase(requestID, passphrase string) error {
	return a.api.ResolvePassphrase(requestID, passphrase)
}

func (a *App) CancelPassphrase(requestID string) error {
	return a.api.CancelPassphrase(requestID)
}

func (a *App) ResolveAgentConfirm(sessionID, requestID, decision string) error {
	return a.api.ResolveAgentConfirm(sessionID, requestID, decision)
}

// The AI chat door; every rule behind these lines lives in presentation's handlers_ai.go.

func (a *App) AISendMessage(chatID, sessionID, text, localRoot string) error {
	return a.api.AISendMessage(chatID, sessionID, text, localRoot)
}

func (a *App) AICancelChat(chatID string) error {
	return a.api.AICancelChat(chatID)
}

func (a *App) AIChatHistory(chatID string) []presentation.MessageDTO {
	return a.api.AIChatHistory(chatID)
}

func (a *App) AIChatHistoryList() ([]presentation.AIChatSummaryDTO, error) {
	return a.api.AIChatHistoryList()
}

func (a *App) AIRestoreChat(chatID, savedChatID string) error {
	return a.api.AIRestoreChat(chatID, savedChatID)
}

func (a *App) AIResolveConfirm(sessionID, requestID string, allow bool) error {
	return a.api.AIResolveConfirm(sessionID, requestID, allow)
}

func (a *App) SaveAISettings(ai presentation.AISettingsDTO, masterPassword string) error {
	return a.api.SaveAISettings(ai, masterPassword)
}

func (a *App) SetAIKey(key string) error {
	return a.api.SetAIKey(key)
}

func (a *App) AIGetPairing() (presentation.AIPairingDTO, error) {
	return a.api.AIGetPairing()
}

func (a *App) AIRotatePairingToken() error {
	return a.api.AIRotatePairingToken()
}

func (a *App) ResolvePeerTrust(sessionID, action, fingerprint string) error {
	return a.api.ResolvePeerTrust(sessionID, action, fingerprint)
}

func (a *App) GetPeerTrust() ([]presentation.PeerTrustDTO, error) {
	return a.api.GetPeerTrust()
}

func (a *App) RemovePeerTrust(scope, subject string) error {
	return a.api.RemovePeerTrust(scope, subject)
}

func (a *App) SearchAuditLog(query, sessionID, connectionID, category string, limit, offset int) ([]presentation.AuditEntryDTO, error) {
	return a.api.SearchAuditLog(query, sessionID, connectionID, category, limit, offset)
}

func (a *App) DeleteAuditEntry(id int64) error {
	return a.api.DeleteAuditEntry(id)
}

func (a *App) ClearAuditLog(category string) error {
	return a.api.ClearAuditLog(category)
}

func (a *App) GetAuditSessionState() presentation.AuditSessionStateDTO {
	return a.api.GetAuditSessionState()
}

func (a *App) EnableAuditSecretLogging(confirmed bool) error {
	return a.api.EnableAuditSecretLogging(confirmed)
}

func (a *App) DisableAuditSecretLogging() {
	a.api.DisableAuditSecretLogging()
}

func (a *App) ReportActivity() {
	a.api.ReportActivity()
}

func (a *App) ReportMinimized() {
	a.api.ReportMinimized()
}

func (a *App) ReportRestored() {
	a.api.ReportRestored()
}

func (a *App) GetKeys() ([]presentation.IdentityDTO, error) {
	return a.api.GetKeys()
}

func (a *App) GetKeyUsages(id string) ([]presentation.KeyUsageDTO, error) {
	return a.api.GetKeyUsages(id)
}

func (a *App) GenerateKey(algorithm string, bits int, comment, passphrase string, opts presentation.KeyOptionsDTO) (presentation.IdentityDTO, error) {
	return a.api.GenerateKey(algorithm, bits, comment, passphrase, opts)
}

func (a *App) ImportKey(pemBase64, passphrase, comment string, opts presentation.KeyOptionsDTO) (presentation.IdentityDTO, error) {
	return a.api.ImportKey(pemBase64, passphrase, comment, opts)
}

func (a *App) RenameKey(id, comment string) error {
	return a.api.RenameKey(id, comment)
}

func (a *App) SetKeyPolicy(id string, opts presentation.KeyOptionsDTO) error {
	return a.api.SetKeyPolicy(id, opts)
}

func (a *App) ChangeKeyPassphrase(id, oldPassphrase, newPassphrase string) error {
	return a.api.ChangeKeyPassphrase(id, oldPassphrase, newPassphrase)
}

func (a *App) DeleteKey(id string) error {
	return a.api.DeleteKey(id)
}

func (a *App) ExportKey(id, masterPassword, passphrase, exportPassphrase string) (string, error) {
	return a.api.ExportKey(id, masterPassword, passphrase, exportPassphrase)
}

func (a *App) DeployKey(sessionID, identityID string) (presentation.DeployResultDTO, error) {
	return a.api.DeployKey(sessionID, identityID)
}

func (a *App) PlanKeyMigration(masterPassword string) (presentation.MigrationPlanDTO, error) {
	return a.api.PlanKeyMigration(masterPassword)
}

func (a *App) CompleteKeyMigration(masterPassword string, answers map[string]string) (presentation.MigrationReportDTO, error) {
	return a.api.CompleteKeyMigration(masterPassword, answers)
}

func (a *App) ImportPuTTYPPK(ppkBase64, passphrase string) (string, error) {
	return a.api.ImportPuTTYPPK(ppkBase64, passphrase)
}

func (a *App) ImportPuTTYReg(regContent string) ([]presentation.PuTTYSessionDTO, error) {
	return a.api.ImportPuTTYReg(regContent)
}

func (a *App) ImportPuTTYRegAsConnections(regContent, folderID string) ([]presentation.ConnectionDTO, error) {
	return a.api.ImportPuTTYRegAsConnections(regContent, folderID)
}

func (a *App) GetSSHConfigDefaultPath() (string, error) {
	return a.api.GetSSHConfigDefaultPath()
}

func (a *App) PreviewSSHConfig(path string) (presentation.SSHConfigPreviewDTO, error) {
	return a.api.PreviewSSHConfig(path)
}

func (a *App) ImportSSHConfig(path string, aliases []string, folderID string, importKeys bool) (presentation.SSHConfigImportResultDTO, error) {
	return a.api.ImportSSHConfig(path, aliases, folderID, importKeys)
}

func (a *App) OpenSession(connectionID string) (string, error) {
	return a.api.OpenSession(connectionID)
}

func (a *App) CloseSession(sessionID string) error {
	return a.api.CloseSession(sessionID)
}

func (a *App) GetSessionState(sessionID string) (presentation.SessionDTO, error) {
	return a.api.GetSessionState(sessionID)
}

func (a *App) GetPlatform() string {
	return a.api.GetPlatform()
}

func (a *App) SendTerminalInput(sessionID, data, commandLine string) error {
	return a.api.SendTerminalInput(sessionID, data, commandLine)
}

func (a *App) TerminalResize(sessionID string, cols, rows int) error {
	return a.api.TerminalResize(sessionID, cols, rows)
}

func (a *App) ReportEmbedViewport(sessionID string, widthPx, heightPx int, devicePixelRatio float64) error {
	return a.api.ReportEmbedViewport(sessionID, widthPx, heightPx, devicePixelRatio)
}

func (a *App) ReportEmbedActivity(sessionID string, active bool) error {
	return a.api.ReportEmbedActivity(sessionID, active)
}

func (a *App) ListPath(sessionID, path string) ([]presentation.RemoteNodeDTO, error) {
	return a.api.ListPath(sessionID, path)
}

func (a *App) RemovePath(sessionID, path string) error {
	return a.api.RemovePath(sessionID, path)
}

func (a *App) MkdirPath(sessionID, parentPath, name string) error {
	return a.api.MkdirPath(sessionID, parentPath, name)
}

func (a *App) CreateFilePath(sessionID, parentPath, name string) error {
	return a.api.CreateFilePath(sessionID, parentPath, name)
}

func (a *App) RenamePath(sessionID, oldPath, newPath string) error {
	return a.api.RenamePath(sessionID, oldPath, newPath)
}

func (a *App) Chmod(sessionID, remotePath string, mode uint32) error {
	return a.api.Chmod(sessionID, remotePath, mode)
}

func (a *App) Chown(sessionID, remotePath string, uid, gid int) error {
	return a.api.Chown(sessionID, remotePath, uid, gid)
}

func (a *App) ChmodRecursive(sessionID, remotePath string, mode uint32, applyTo string) error {
	return a.api.ChmodRecursive(sessionID, remotePath, mode, applyTo)
}

func (a *App) ChownRecursive(sessionID, remotePath string, uid, gid int, applyTo string) error {
	return a.api.ChownRecursive(sessionID, remotePath, uid, gid, applyTo)
}

func (a *App) RemoveLocalPath(localPath string) error {
	return a.api.RemoveLocalPath(localPath)
}

func (a *App) MkdirLocalPath(dirPath string) error {
	return a.api.MkdirLocalPath(dirPath)
}

func (a *App) RenameLocalPath(oldPath, newPath string) error {
	return a.api.RenameLocalPath(oldPath, newPath)
}

func (a *App) CreateLocalFile(localPath string) error {
	return a.api.CreateLocalFile(localPath)
}

func (a *App) CopyLocalPath(srcPath, destDir string) error {
	return a.api.CopyLocalPath(srcPath, destDir)
}

func (a *App) Upload(sessionID, localPath, remotePath string) error {
	return a.api.Upload(sessionID, localPath, remotePath)
}

func (a *App) Download(sessionID, remotePath, localDir string) error {
	return a.api.Download(sessionID, remotePath, localDir)
}

func (a *App) GetVersionInfo() presentation.VersionInfoDTO {
	return a.api.GetVersionInfo()
}

func (a *App) GetUpdateStatus() presentation.UpdateStatusDTO {
	return a.api.GetUpdateStatus()
}

func (a *App) ListLocales() []presentation.LocaleInfoDTO {
	return a.api.ListLocales()
}

func (a *App) GetLocaleMessages(code string) (presentation.LocaleMessagesDTO, error) {
	return a.api.GetLocaleMessages(code)
}

func (a *App) PlanUpload(sessionID string, localPaths []string, remoteDir string) (presentation.TransferPlanDTO, error) {
	return a.api.PlanUpload(sessionID, localPaths, remoteDir)
}

func (a *App) PlanDownload(sessionID string, remotePaths []string, localDir string) (presentation.TransferPlanDTO, error) {
	return a.api.PlanDownload(sessionID, remotePaths, localDir)
}

func (a *App) PlanLocalCopy(srcPaths []string, destDir string) (presentation.TransferPlanDTO, error) {
	return a.api.PlanLocalCopy(srcPaths, destDir)
}

func (a *App) ExecuteUpload(sessionID string, req presentation.ExecutePlanDTO) error {
	return a.api.ExecuteUpload(sessionID, req)
}

func (a *App) ExecuteDownload(sessionID string, req presentation.ExecutePlanDTO) error {
	return a.api.ExecuteDownload(sessionID, req)
}

func (a *App) ExecuteLocalCopy(req presentation.ExecutePlanDTO) error {
	return a.api.ExecuteLocalCopy(req)
}

func (a *App) CancelTransfer(transferID string) {
	a.api.CancelTransfer(transferID)
}

func (a *App) GetKnownHosts() ([]presentation.KnownHostDTO, error) {
	return a.api.GetKnownHosts()
}

func (a *App) RemoveKnownHost(host string) error {
	return a.api.RemoveKnownHost(host)
}

func (a *App) SelectLocalFile() (string, error) {
	return a.api.SelectLocalFile()
}

func (a *App) SelectLocalDirectory() (string, error) {
	return a.api.SelectLocalDirectory()
}

func (a *App) GetPingResults() []presentation.PingResultDTO {
	return a.api.GetPingResults()
}

func (a *App) PingConnection(connID string) {
	a.api.PingConnection(connID)
}

func (a *App) RefreshPings() {
	a.api.RefreshPings()
}

func (a *App) ListLocalPath(dirPath string, includeHidden bool) ([]presentation.LocalNodeDTO, error) {
	return a.api.ListLocalPath(dirPath, includeHidden)
}

func (a *App) GetPortableDataRoot() (string, error) {
	return a.api.GetPortableDataRoot()
}

func (a *App) GetUserHomeDir() (string, error) {
	return a.api.GetUserHomeDir()
}

func (a *App) GetTempDir() (string, error) {
	return a.api.GetTempDir()
}

func (a *App) OpenFileWithSystem(localPath, editorPath string) error {
	return a.api.OpenFileWithSystem(localPath, editorPath)
}

func (a *App) StartFileWatch(localPath string) {
	a.api.StartFileWatch(localPath)
}

func (a *App) GetSettings() (presentation.AppSettingsDTO, error) {
	return a.api.GetSettings()
}

func (a *App) SaveSettings(dto presentation.AppSettingsDTO) error {
	return a.api.SaveSettings(dto)
}

func (a *App) ListPlugins() ([]presentation.PluginDTO, error) {
	return a.api.ListPlugins()
}

func (a *App) PingPlugin(pluginID string) (presentation.PluginPingResultDTO, error) {
	return a.api.PingPlugin(pluginID)
}

func (a *App) StartPlugin(pluginID string) error {
	return a.api.StartPlugin(pluginID)
}

func (a *App) SetPluginEnabled(pluginID string, enabled bool) error {
	return a.api.SetPluginEnabled(pluginID, enabled)
}

func (a *App) SelectPluginSourceDir() (string, error) {
	return a.api.SelectPluginSourceDir()
}

func (a *App) PreviewPluginInstall(sourceDir string) (presentation.PluginInstallPreviewDTO, error) {
	return a.api.PreviewPluginInstall(sourceDir)
}

func (a *App) SelectPluginBundleFile() (string, error) {
	return a.api.SelectPluginBundleFile()
}

func (a *App) GetPluginSettings() (presentation.PluginSettingsDTO, error) {
	return a.api.GetPluginSettings()
}

func (a *App) SavePluginSettings(dto presentation.PluginSettingsDTO, masterPassword string) (presentation.PluginSettingsSaveResultDTO, error) {
	return a.api.SavePluginSettings(dto, masterPassword)
}

func (a *App) GeneratePluginPublisherKeyPair() (presentation.PluginPublisherKeyPairDTO, error) {
	return a.api.GeneratePluginPublisherKeyPair()
}

func (a *App) ValidateTrustedPublisherKey(keyB64 string) error {
	return a.api.ValidateTrustedPublisherKey(keyB64)
}

func (a *App) InstallPlugin(sourceDir string, grantSecretAccess bool, grantAuthProviderAccess bool, grantTunnelProviderAccess bool, grantMultiSessionAccess bool, grantArbitraryNetworkAccess bool, grantExecAccess bool) (presentation.PluginDTO, error) {
	return a.api.InstallPlugin(sourceDir, grantSecretAccess, grantAuthProviderAccess, grantTunnelProviderAccess, grantMultiSessionAccess, grantArbitraryNetworkAccess, grantExecAccess)
}

func (a *App) GetPluginConnectionProtocols() []presentation.ConnectionProtocolDTO {
	return a.api.GetPluginConnectionProtocols()
}

func (a *App) GetPluginContributions() presentation.PluginContributionsDTO {
	return a.api.GetPluginContributions()
}

func (a *App) ExecutePluginCommand(pluginID, commandID string, args json.RawMessage) (json.RawMessage, error) {
	return a.api.ExecutePluginCommand(pluginID, commandID, args)
}

func (a *App) PreparePluginViewPanel(pluginID, panelID string) (string, error) {
	return a.api.PreparePluginViewPanel(pluginID, panelID)
}

func (a *App) RelayPluginViewMessage(token string, message json.RawMessage) error {
	return a.api.RelayPluginViewMessage(token, message)
}

func (a *App) ReleasePluginViewPanel(token string) {
	a.api.ReleasePluginViewPanel(token)
}

func (a *App) ListPluginSources() ([]presentation.PluginSourceDTO, error) {
	return a.api.ListPluginSources()
}

func (a *App) ListGitHubRepositories() ([]presentation.GitHubRepositoryDTO, error) {
	return a.api.ListGitHubRepositories()
}

func (a *App) AddGitHubRepository(req presentation.AddGitHubRepositoryRequest) error {
	return a.api.AddGitHubRepository(req)
}

func (a *App) RemoveGitHubRepository(repoURL string) error {
	return a.api.RemoveGitHubRepository(repoURL)
}

func (a *App) SetGitHubRepositoryTrust(req presentation.SetGitHubRepositoryTrustRequest) error {
	return a.api.SetGitHubRepositoryTrust(req)
}

func (a *App) FetchGitHubPlugins(req presentation.FetchGitHubPluginsRequest) (*presentation.GitHubPluginListDTO, error) {
	return a.api.FetchGitHubPlugins(req)
}

func (a *App) PreviewGitHubPluginInstall(repoURL, releaseTag string) (presentation.GitHubPluginPreviewResponseDTO, error) {
	return a.api.PreviewGitHubPluginInstall(repoURL, releaseTag)
}

func (a *App) InstallGitHubPlugin(repoURL, releaseTag string, grantSecretAccess bool, grantAuthProviderAccess bool, grantTunnelProviderAccess bool, grantMultiSessionAccess bool, grantArbitraryNetworkAccess bool, grantExecAccess bool) error {
	return a.api.InstallGitHubPlugin(repoURL, releaseTag, grantSecretAccess, grantAuthProviderAccess, grantTunnelProviderAccess, grantMultiSessionAccess, grantArbitraryNetworkAccess, grantExecAccess)
}

func (a *App) UninstallGitHubPlugin(pluginID string, removeData bool) error {
	return a.api.UninstallGitHubPlugin(pluginID, removeData)
}

func (a *App) PrepareDetachTab(tabID string) error {
	return a.api.PrepareDetachTab(tabID)
}

func (a *App) DetachTab(req presentation.DetachRequestDTO) error {
	return a.api.DetachTab(req)
}

func (a *App) AckDetachedTabReturned(tabID string) {
	a.api.AckDetachedTabReturned(tabID)
}

func (a *App) CancelDetachTab(tabID string) {
	a.api.CancelDetachTab(tabID)
}

func (a *App) DetachDropPoint() presentation.DropPointDTO {
	return a.api.DetachDropPoint()
}
