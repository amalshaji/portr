package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/amalshaji/portr/internal/server/admin/models"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
)

func TestGetConnections_NoTeamHeader_ReturnsBadRequest(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	// Create a regular user and session so auth passes but team header is missing
	user := CreateTestUser(t, db, "noshheader@example.com", false)
	sess := CreateSessionForUser(t, db, user)

	req := httptest.NewRequest("GET", "/api/v1/connections/", nil)
	req.Header.Set("Cookie", SessionCookieValue(sess))

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected status %d Bad Request when X-Team-Slug header is missing, got %d", http.StatusBadRequest, resp.StatusCode)
	}

	var body map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("failed to decode response body: %v", err)
	}

	if errMsg, ok := body["error"].(string); !ok || !strings.Contains(errMsg, "Team slug") {
		t.Fatalf("expected team slug error in response, got: %v", body)
	}
}

func TestGetConnections_AsTeamUser_ReturnsConnections(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	// Create user and team, add user as team admin
	user := CreateTestUser(t, db, "connuser@example.com", false)
	team, teamUser := CreateTeamAndTeamUser(t, db, "Conn Team", user, "admin")

	// Create a connection directly in DB for this team
	subdomain := "mysubdomain"
	conn := models.NewConnection(models.ConnectionTypeHTTP, &subdomain, teamUser)
	conn.Status = models.ConnectionStatusActive

	if err := db.Create(conn).Error; err != nil {
		t.Fatalf("failed to create connection in DB: %v", err)
	}

	// Create session for user
	sess := CreateSessionForUser(t, db, user)

	req := httptest.NewRequest("GET", "/api/v1/connections/", nil)
	req.Header.Set("Cookie", SessionCookieValue(sess))
	req.Header.Set("X-Team-Slug", team.Slug)

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200 OK for team user getting connections, got %d", resp.StatusCode)
	}

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("failed to read response body: %v", err)
	}
	bodyStr := string(bodyBytes)

	// Ensure response contains the connection ID we created
	if !strings.Contains(bodyStr, conn.ID) {
		t.Fatalf("expected response to contain connection id %s, response: %s", conn.ID, bodyStr)
	}
	if !strings.Contains(bodyStr, `"base_domain":"example.test"`) {
		t.Fatalf("expected response to contain the tunnel domain, response: %s", bodyStr)
	}
}

func TestGetConnections_NoTrailingSlashSucceeds(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	user := CreateTestUser(t, db, "conn-no-slash@example.com", false)
	team, _ := CreateTeamAndTeamUser(t, db, "Conn No Slash Team", user, "admin")
	sess := CreateSessionForUser(t, db, user)

	req := httptest.NewRequest("GET", "/api/v1/connections?type=recent", nil)
	req.Header.Set("Cookie", SessionCookieValue(sess))
	req.Header.Set("X-Team-Slug", team.Slug)

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200 OK, got %d", resp.StatusCode)
	}
}

func TestGetConnections_ClampsInvalidPagination(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	user := CreateTestUser(t, db, "connclamp@example.com", false)
	team, teamUser := CreateTeamAndTeamUser(t, db, "Conn Clamp Team", user, "admin")
	subdomain := "connclamp"
	conn := models.NewConnection(models.ConnectionTypeHTTP, &subdomain, teamUser)
	if err := db.Create(conn).Error; err != nil {
		t.Fatalf("failed to create connection in DB: %v", err)
	}
	sess := CreateSessionForUser(t, db, user)

	req := httptest.NewRequest("GET", "/api/v1/connections/?page=-10&page_size=-50", nil)
	req.Header.Set("Cookie", SessionCookieValue(sess))
	req.Header.Set("X-Team-Slug", team.Slug)

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200 OK for clamped pagination, got %d", resp.StatusCode)
	}

	var body map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("failed to decode response body: %v", err)
	}
	if _, ok := body["count"].(float64); !ok {
		t.Fatalf("expected count in response, got: %v", body)
	}
	if _, ok := body["data"].([]interface{}); !ok {
		t.Fatalf("expected data array in response, got: %v", body)
	}
}

func TestCreateConnection_HTTP_Success(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	// Create a user and team user (the team user provides the secret key)
	user := CreateTestUser(t, db, "creator@example.com", false)
	_, teamUser := CreateTeamAndTeamUser(t, db, "CreateConn Team", user, "admin")

	// Build request payload using the team user's secret key
	payload := map[string]interface{}{
		"secret_key":      teamUser.SecretKey,
		"connection_type": "http",
		"subdomain":       "uniquesubdomain",
	}
	payloadBytes, _ := json.Marshal(payload)

	req := httptest.NewRequest("POST", "/api/v1/connections/", bytes.NewReader(payloadBytes))
	req.Header.Set("Content-Type", "application/json")

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected status 200 OK for successful create, got %d: %s", resp.StatusCode, string(body))
	}

	var respBody map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&respBody); err != nil {
		t.Fatalf("failed to decode response body: %v", err)
	}

	connID, ok := respBody["connection_id"].(string)
	if !ok || connID == "" {
		t.Fatalf("expected connection_id in response, got: %v", respBody)
	}

	// Verify connection exists in DB and has expected fields
	var createdConn models.Connection
	if err := db.Preload("Team").Preload("CreatedBy").Where("id = ?", connID).First(&createdConn).Error; err != nil {
		t.Fatalf("expected connection to be saved in DB: %v", err)
	}

	if createdConn.TeamID != teamUser.Team.ID {
		t.Fatalf("expected connection.TeamID %d to equal teamUser.Team.ID %d", createdConn.TeamID, teamUser.Team.ID)
	}
	if createdConn.CreatedByID != teamUser.ID {
		t.Fatalf("expected connection.CreatedByID %d to equal teamUser.ID %d", createdConn.CreatedByID, teamUser.ID)
	}
	if createdConn.Subdomain == nil || *createdConn.Subdomain != "uniquesubdomain" {
		t.Fatalf("expected subdomain 'uniquesubdomain', got %v", createdConn.Subdomain)
	}
}

func TestCreateConnection_NoTrailingSlashSucceeds(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	user := CreateTestUser(t, db, "creator-no-slash@example.com", false)
	_, teamUser := CreateTeamAndTeamUser(t, db, "CreateConn No Slash Team", user, "admin")

	payload := map[string]interface{}{
		"secret_key":      teamUser.SecretKey,
		"connection_type": "http",
		"subdomain":       "uniquesubdomainnoslash",
	}
	payloadBytes, _ := json.Marshal(payload)

	req := httptest.NewRequest("POST", "/api/v1/connections", bytes.NewReader(payloadBytes))
	req.Header.Set("Content-Type", "application/json")

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected status 200 OK, got %d: %s", resp.StatusCode, string(body))
	}
}

func TestCreateConnection_MissingSubdomain_BadRequest(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	user := CreateTestUser(t, db, "nosub@example.com", false)
	_, teamUser := CreateTeamAndTeamUser(t, db, "NoSub Team", user, "admin")

	payload := map[string]interface{}{
		"secret_key":      teamUser.SecretKey,
		"connection_type": "http",
		// missing subdomain
	}
	payloadBytes, _ := json.Marshal(payload)

	req := httptest.NewRequest("POST", "/api/v1/connections/", bytes.NewReader(payloadBytes))
	req.Header.Set("Content-Type", "application/json")

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected status 400 Bad Request for missing subdomain, got %d: %s", resp.StatusCode, string(body))
	}

	var body map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("failed to decode response body: %v", err)
	}
	if msg, ok := body["message"].(string); !ok || !strings.Contains(msg, "Subdomain is required") {
		t.Fatalf("expected subdomain required message, got: %v", body)
	}
}

func TestCreateConnection_SecretKeyInvalid_Unauthorized(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	payload := map[string]interface{}{
		"secret_key":      "invalidsecret",
		"connection_type": "http",
		"subdomain":       "some-sub",
	}
	payloadBytes, _ := json.Marshal(payload)

	req := httptest.NewRequest("POST", "/api/v1/connections/", bytes.NewReader(payloadBytes))
	req.Header.Set("Content-Type", "application/json")

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusUnauthorized {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected status 401 Unauthorized for invalid secret key, got %d: %s", resp.StatusCode, string(body))
	}
}

func TestCreateConnection_SubdomainConflict_Conflict(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	// Create an owner user, team and teamUser
	user := CreateTestUser(t, db, "ownerconflict@example.com", false)
	_, teamUser := CreateTeamAndTeamUser(t, db, "Conflict Team", user, "admin")

	// Create an existing connection using the same subdomain and active status
	sub := "conflictdomain"
	existing := models.NewConnection(models.ConnectionTypeHTTP, &sub, teamUser)
	existing.Status = models.ConnectionStatusActive
	if err := db.Create(existing).Error; err != nil {
		t.Fatalf("failed to create existing connection: %v", err)
	}

	// Attempt to create another connection with same subdomain
	payload := map[string]interface{}{
		"secret_key":      teamUser.SecretKey,
		"connection_type": "http",
		"subdomain":       sub,
	}
	payloadBytes, _ := json.Marshal(payload)

	req := httptest.NewRequest("POST", "/api/v1/connections/", bytes.NewReader(payloadBytes))
	req.Header.Set("Content-Type", "application/json")

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusConflict {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected status 409 Conflict for duplicate subdomain, got %d: %s", resp.StatusCode, string(body))
	}
}

func TestCreateConnection_ReusesOwnReservedSubdomain(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	user := CreateTestUser(t, db, "reserved-owner@example.com", false)
	_, teamUser := CreateTeamAndTeamUser(t, db, "Reserved Owner Team", user, "admin")

	sub := "reserved-retry"
	existing := models.NewConnection(models.ConnectionTypeHTTP, &sub, teamUser)
	if err := db.Create(existing).Error; err != nil {
		t.Fatalf("failed to create existing reserved connection: %v", err)
	}

	payload := map[string]interface{}{
		"secret_key":      teamUser.SecretKey,
		"connection_type": "http",
		"subdomain":       sub,
	}
	payloadBytes, _ := json.Marshal(payload)

	req := httptest.NewRequest("POST", "/api/v1/connections/", bytes.NewReader(payloadBytes))
	req.Header.Set("Content-Type", "application/json")

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected status 200 OK for own reserved subdomain, got %d: %s", resp.StatusCode, string(body))
	}

	var respBody map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&respBody); err != nil {
		t.Fatalf("failed to decode response body: %v", err)
	}

	if connID, ok := respBody["connection_id"].(string); !ok || connID != existing.ID {
		t.Fatalf("expected existing connection_id %q, got: %v", existing.ID, respBody)
	}

	var count int64
	if err := db.Model(&models.Connection{}).Where("subdomain = ?", sub).Count(&count).Error; err != nil {
		t.Fatalf("failed to count connections: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected one connection row for subdomain %q, got %d", sub, count)
	}
}

func TestCreateConnection_OtherUsersReservedSubdomainConflicts(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	owner := CreateTestUser(t, db, "reserved-other-owner@example.com", false)
	_, ownerTeamUser := CreateTeamAndTeamUser(t, db, "Reserved Other Owner Team", owner, "admin")
	requester := CreateTestUser(t, db, "reserved-other-requester@example.com", false)
	_, requesterTeamUser := CreateTeamAndTeamUser(t, db, "Reserved Other Requester Team", requester, "admin")

	sub := "reserved-other"
	existing := models.NewConnection(models.ConnectionTypeHTTP, &sub, ownerTeamUser)
	if err := db.Create(existing).Error; err != nil {
		t.Fatalf("failed to create existing reserved connection: %v", err)
	}

	payload := map[string]interface{}{
		"secret_key":      requesterTeamUser.SecretKey,
		"connection_type": "http",
		"subdomain":       sub,
	}
	payloadBytes, _ := json.Marshal(payload)

	req := httptest.NewRequest("POST", "/api/v1/connections/", bytes.NewReader(payloadBytes))
	req.Header.Set("Content-Type", "application/json")

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusConflict {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected status 409 Conflict for another user's reserved subdomain, got %d: %s", resp.StatusCode, string(body))
	}
}

func TestCreateConnection_MissingSecretKey_BadRequest(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)
	payload := map[string]interface{}{
		"secret_key":      "",
		"connection_type": "http",
		"subdomain":       "some-sub",
	}
	payloadBytes, _ := json.Marshal(payload)
	req := httptest.NewRequest("POST", "/api/v1/connections/", bytes.NewReader(payloadBytes))
	req.Header.Set("Content-Type", "application/json")

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected status 400 Bad Request for missing secret key, got %d: %s", resp.StatusCode, string(body))
	}

	var count int64
	if err := db.Model(&models.Connection{}).Count(&count).Error; err != nil {
		t.Fatalf("count connections: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected no connections to be created, got %d", count)
	}
}

func TestCreateConnection_UnsupportedType_BadRequest(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)
	payload := map[string]interface{}{
		"secret_key":      "dummy-secret",
		"connection_type": "udp",
		"subdomain":       "some-sub",
	}
	payloadBytes, _ := json.Marshal(payload)
	req := httptest.NewRequest("POST", "/api/v1/connections/", bytes.NewReader(payloadBytes))
	req.Header.Set("Content-Type", "application/json")

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected status 400 Bad Request for unsupported type, got %d: %s", resp.StatusCode, string(body))
	}

	var count int64
	if err := db.Model(&models.Connection{}).Count(&count).Error; err != nil {
		t.Fatalf("count connections: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected no connections to be created, got %d", count)
	}
}

func TestCreateConnection_InvalidSubdomain_BadRequest(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)
	payload := map[string]interface{}{
		"secret_key":      "dummy-secret",
		"connection_type": "http",
		"subdomain":       "bad subdomain",
	}
	payloadBytes, _ := json.Marshal(payload)
	req := httptest.NewRequest("POST", "/api/v1/connections/", bytes.NewReader(payloadBytes))
	req.Header.Set("Content-Type", "application/json")

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected status 400 Bad Request for invalid subdomain, got %d: %s", resp.StatusCode, string(body))
	}

	var count int64
	if err := db.Model(&models.Connection{}).Count(&count).Error; err != nil {
		t.Fatalf("count connections: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected no connections to be created, got %d", count)
	}
}

func TestCreateConnection_DatabaseRejectsDuplicateReservedSubdomain(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	user := CreateTestUser(t, db, "dbconflict@example.com", false)
	_, teamUser := CreateTeamAndTeamUser(t, db, "DB Conflict Team", user, "admin")
	subdomain := "dbconflictdomain"
	first := models.NewConnection(models.ConnectionTypeHTTP, &subdomain, teamUser)
	first.Status = models.ConnectionStatusReserved
	if err := db.Create(first).Error; err != nil {
		t.Fatalf("failed to create first connection: %v", err)
	}

	caseVariant := strings.ToUpper(subdomain)
	second := models.NewConnection(models.ConnectionTypeHTTP, &caseVariant, teamUser)
	second.Status = models.ConnectionStatusReserved
	if err := db.Create(second).Error; err == nil {
		t.Fatal("expected duplicate reserved subdomain insert to fail")
	}
}

func TestCreateConnection_TCP_Success(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	// Create a user and team user (the team user provides the secret key)
	user := CreateTestUser(t, db, "tcpcreator@example.com", false)
	_, teamUser := CreateTeamAndTeamUser(t, db, "TCP Team", user, "admin")

	// Build request payload for TCP connection (no subdomain required)
	payload := map[string]interface{}{
		"secret_key":      teamUser.SecretKey,
		"connection_type": "tcp",
	}
	payloadBytes, _ := json.Marshal(payload)

	req := httptest.NewRequest("POST", "/api/v1/connections/", bytes.NewReader(payloadBytes))
	req.Header.Set("Content-Type", "application/json")

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected status 200 OK for tcp create, got %d: %s", resp.StatusCode, string(body))
	}

	var respBody map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&respBody); err != nil {
		t.Fatalf("failed to decode response body: %v", err)
	}

	connID, ok := respBody["connection_id"].(string)
	if !ok || connID == "" {
		t.Fatalf("expected connection_id in response for tcp create, got: %v", respBody)
	}

	// Verify DB entry
	var createdConn models.Connection
	if err := db.Where("id = ?", connID).First(&createdConn).Error; err != nil {
		t.Fatalf("expected tcp connection to be saved in DB: %v", err)
	}

	if createdConn.Type != models.ConnectionTypeTCP {
		t.Fatalf("expected connection type %s, got %s", models.ConnectionTypeTCP, createdConn.Type)
	}
}

func TestGetConnections_Pagination(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	// Create user and team, add user as team admin
	user := CreateTestUser(t, db, "pagination@example.com", false)
	team, teamUser := CreateTeamAndTeamUser(t, db, "Pagination Team", user, "admin")

	// Create multiple connections for this team
	connections := make([]models.Connection, 15)
	for i := 0; i < 15; i++ {
		subdomain := fmt.Sprintf("testsubdomain%d", i)
		conn := models.NewConnection(models.ConnectionTypeHTTP, &subdomain, teamUser)
		conn.Status = models.ConnectionStatusActive
		if err := db.Create(conn).Error; err != nil {
			t.Fatalf("failed to create connection %d in DB: %v", i, err)
		}
		connections[i] = *conn
	}

	// Create session for user
	sess := CreateSessionForUser(t, db, user)

	// Test first page with page_size=10
	req := httptest.NewRequest("GET", "/api/v1/connections/?page=1&page_size=10", nil)
	req.Header.Set("Cookie", SessionCookieValue(sess))
	req.Header.Set("X-Team-Slug", team.Slug)

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200 OK for paginated connections, got %d", resp.StatusCode)
	}

	var respBody map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&respBody); err != nil {
		t.Fatalf("failed to decode response body: %v", err)
	}

	// Check count
	count, ok := respBody["count"].(float64)
	if !ok {
		t.Fatalf("expected count in response, got: %v", respBody)
	}
	if count != 15 {
		t.Fatalf("expected count 15, got %v", count)
	}

	// Check data length
	data, ok := respBody["data"].([]interface{})
	if !ok {
		t.Fatalf("expected data array in response, got: %v", respBody)
	}
	if len(data) != 10 {
		t.Fatalf("expected 10 items on first page, got %d", len(data))
	}

	// Test second page
	req2 := httptest.NewRequest("GET", "/api/v1/connections/?page=2&page_size=10", nil)
	req2.Header.Set("Cookie", SessionCookieValue(sess))
	req2.Header.Set("X-Team-Slug", team.Slug)

	resp2 := DoRequest(t, srv, req2)
	defer resp2.Body.Close()

	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200 OK for second page, got %d", resp2.StatusCode)
	}

	var respBody2 map[string]interface{}
	if err := json.NewDecoder(resp2.Body).Decode(&respBody2); err != nil {
		t.Fatalf("failed to decode response body: %v", err)
	}

	data2, ok := respBody2["data"].([]interface{})
	if !ok {
		t.Fatalf("expected data array in response, got: %v", respBody2)
	}
	if len(data2) != 5 {
		t.Fatalf("expected 5 items on second page, got %d", len(data2))
	}
}

func TestCreateConnection_DatabaseOutageIsNotAnInvalidKey(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := NewTestServer(t, db)
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest("POST", "/api/v1/connections/",
		strings.NewReader(`{"secret_key":"key","connection_type":"tcp"}`))
	req.Header.Set("Content-Type", "application/json")
	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected status 503, got %d", resp.StatusCode)
	}
}

func TestCreateConnection_SendsTunnelAddress(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	_, member := CreateTeamAndTeamUser(t, db, "Acme", CreateTestUser(t, db, "dev@example.com", false), models.RoleAdmin)

	for domain, wants := range map[string]map[string]string{
		"example.net": {"http": `"tunnel_url":"https://shop.example.net"`, "tcp": `"tunnel_host":"example.net"`},
		"example.org": {"http": `"tunnel_url":"https://shop.example.org"`, "tcp": `"tunnel_host":"example.org"`},
	} {
		srv := NewTestServerWithConfig(t, db, func(cfg *serverConfig.AdminConfig) { cfg.TunnelDomain = domain })
		for connectionType, want := range wants {
			body := fmt.Sprintf(`{"secret_key":%q,"connection_type":%q,"subdomain":"shop"}`, member.SecretKey, connectionType)
			req := httptest.NewRequest("POST", "/api/v1/connections/", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			resp := DoRequest(t, srv, req)
			got, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK || !strings.Contains(string(got), want) {
				t.Errorf("%s on %s: status %d, body %s, want %s", connectionType, domain, resp.StatusCode, got, want)
			}
		}
	}
}

func TestDashboardDoesNotAnswerOnTunnelDomain(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := NewTestServerWithConfig(t, db, func(cfg *serverConfig.AdminConfig) {
		cfg.Domain = "app.example.com"
		cfg.TunnelDomain = "example.net"
	})
	for host, want := range map[string]int{
		"app.example.com":  http.StatusOK,
		"localhost:8000":   http.StatusOK,
		"example.net":      http.StatusNotFound,
		"shop.example.net": http.StatusNotFound,
	} {
		req := httptest.NewRequest("GET", "/api/v1/healthcheck", nil)
		req.Host = host
		resp := DoRequest(t, srv, req)
		_ = resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s: status %d, want %d", host, resp.StatusCode, want)
		}
	}
}

func TestCreateConnection_SavesRegion(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	_, member := CreateTeamAndTeamUser(t, db, "Acme", CreateTestUser(t, db, "dev@example.com", false), models.RoleAdmin)

	create := func(region, connectionType string) models.Connection {
		t.Helper()
		srv := NewTestServerWithConfig(t, db, func(cfg *serverConfig.AdminConfig) { cfg.Region = region })
		body := fmt.Sprintf(`{"secret_key":%q,"connection_type":%q,"subdomain":"shop"}`, member.SecretKey, connectionType)
		req := httptest.NewRequest("POST", "/api/v1/connections/", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp := DoRequest(t, srv, req)
		defer resp.Body.Close()
		var created struct {
			ConnectionID string `json:"connection_id"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&created); err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("create connection: status %d, error %v", resp.StatusCode, err)
		}
		var stored models.Connection
		if err := db.First(&stored, "id = ?", created.ConnectionID).Error; err != nil {
			t.Fatalf("load connection: %v", err)
		}
		return stored
	}

	unset := create("", "http")
	if unset.Region != "" {
		t.Errorf("server without a region saved %q", unset.Region)
	}
	// The unused request is handed out again, now by a server with a region.
	if again := create("in", "http"); again.ID != unset.ID || again.Region != "in" {
		t.Errorf("reused request = %q in region %q", again.ID, again.Region)
	}
	if tcp := create("in", "tcp"); tcp.Region != "in" {
		t.Errorf("tcp tunnel saved region %q", tcp.Region)
	}
}
