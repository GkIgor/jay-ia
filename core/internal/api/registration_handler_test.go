package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/GkIgor/jay-ia/core/internal/permission"
	"github.com/GkIgor/jay-ia/core/internal/service"
	"github.com/GkIgor/jay-ia/core/internal/storage"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

func setupTestRPCEnvironment(t *testing.T) (*Router, *service.RegistrationService) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("falha ao abrir banco sqlite em memória: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	ddl := `
	CREATE TABLE IF NOT EXISTS registrations (
		id TEXT PRIMARY KEY NOT NULL,
		metadata_json TEXT NOT NULL DEFAULT '{}',
		status INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
		updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
	);
	CREATE TABLE IF NOT EXISTS shared_rules (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		registration_id TEXT NOT NULL,
		target_scope INTEGER NOT NULL DEFAULT 0,
		pattern TEXT NOT NULL,
		match_type INTEGER NOT NULL DEFAULT 1,
		allowed_actions INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
		FOREIGN KEY (registration_id) REFERENCES registrations(id) ON DELETE CASCADE
	);
	`
	if _, err := db.Exec(ddl); err != nil {
		t.Fatalf("falha ao executar DDL de teste: %v", err)
	}

	regRepo, err := storage.NewRegistrationRepository(db)
	if err != nil {
		t.Fatalf("falha ao instanciar RegistrationRepository: %v", err)
	}

	ruleRepo, err := storage.NewSharedRuleRepository(db)
	if err != nil {
		t.Fatalf("falha ao instanciar SharedRuleRepository: %v", err)
	}

	evaluator := permission.NewEvaluator()

	svc, err := service.NewRegistrationService(regRepo, ruleRepo, evaluator)
	if err != nil {
		t.Fatalf("falha ao instanciar RegistrationService: %v", err)
	}

	handler, err := NewRegistrationHandler(svc)
	if err != nil {
		t.Fatalf("falha ao instanciar RegistrationHandler: %v", err)
	}

	router := NewRouter()
	handler.RegisterRoutes(router)

	return router, svc
}

func TestRegistrationHandler_RegisterClient_RPC(t *testing.T) {
	router, _ := setupTestRPCEnvironment(t)

	reqPayload := ipc.RegisterClientRequest{
		ClientID: "client_cpp",
		Metadata: `{"platform":"linux"}`,
	}
	reqEnv, _ := ipc.NewRequestEnvelope(ipc.MsgRegisterClient, "client_cpp", reqPayload)
	rawBytes, _ := json.Marshal(reqEnv)

	respBytes := router.Dispatch(context.Background(), rawBytes)
	var respEnv ipc.ResponseEnvelope
	if err := json.Unmarshal(respBytes, &respEnv); err != nil {
		t.Fatalf("falha ao desserializar resposta JSON: %v", err)
	}

	if respEnv.Status != ipc.ErrSuccess {
		t.Fatalf("esperava Status 0, obteve %d", respEnv.Status)
	}

	var regResp ipc.RegisterClientResponse
	if err := ipc.UnmarshalPayload(respEnv.Payload, &regResp); err != nil {
		t.Fatalf("falha ao desserializar payload de resposta: %v", err)
	}

	if regResp.Registration.ID != "client_cpp" || regResp.Registration.Status != 1 {
		t.Errorf("dados de registro incorretos: %+v", regResp.Registration)
	}
}

func TestRegistrationHandler_GetRegistration_RPC(t *testing.T) {
	router, svc := setupTestRPCEnvironment(t)
	ctx := context.Background()

	_, _ = svc.RegisterClient(ctx, "client_cpp", "")

	reqPayload := ipc.GetRegistrationRequest{
		RegistrationID: "client_cpp",
	}
	reqEnv, _ := ipc.NewRequestEnvelope(ipc.MsgGetRegistration, "client_cpp", reqPayload)
	rawBytes, _ := json.Marshal(reqEnv)

	respBytes := router.Dispatch(context.Background(), rawBytes)
	var respEnv ipc.ResponseEnvelope
	_ = json.Unmarshal(respBytes, &respEnv)

	if respEnv.Status != ipc.ErrSuccess {
		t.Fatalf("esperava Status 0, obteve %d", respEnv.Status)
	}

	var getResp ipc.GetRegistrationResponse
	_ = ipc.UnmarshalPayload(respEnv.Payload, &getResp)
	if getResp.Registration.ID != "client_cpp" {
		t.Errorf("esperava registration_id 'client_cpp', obteve %s", getResp.Registration.ID)
	}
}

func TestRegistrationHandler_UnregisterClient_RPC(t *testing.T) {
	router, svc := setupTestRPCEnvironment(t)
	ctx := context.Background()

	_, _ = svc.RegisterClient(ctx, "client_to_del", "")

	reqPayload := ipc.UnregisterClientRequest{
		ClientID: "client_to_del",
	}
	reqEnv, _ := ipc.NewRequestEnvelope(ipc.MsgUnregisterClient, "client_to_del", reqPayload)
	rawBytes, _ := json.Marshal(reqEnv)

	respBytes := router.Dispatch(context.Background(), rawBytes)
	var respEnv ipc.ResponseEnvelope
	_ = json.Unmarshal(respBytes, &respEnv)

	if respEnv.Status != ipc.ErrSuccess {
		t.Fatalf("esperava Status 0 no desregistro, obteve %d", respEnv.Status)
	}
}

func TestRegistrationHandler_ListRegistrations_RPC(t *testing.T) {
	router, svc := setupTestRPCEnvironment(t)
	ctx := context.Background()

	_, _ = svc.RegisterClient(ctx, "client_1", "")
	_, _ = svc.RegisterClient(ctx, "client_2", "")

	reqEnv, _ := ipc.NewRequestEnvelope(ipc.MsgListRegistrations, "client_1", nil)
	rawBytes, _ := json.Marshal(reqEnv)

	respBytes := router.Dispatch(context.Background(), rawBytes)
	var respEnv ipc.ResponseEnvelope
	_ = json.Unmarshal(respBytes, &respEnv)

	if respEnv.Status != ipc.ErrSuccess {
		t.Fatalf("esperava Status 0, obteve %d", respEnv.Status)
	}

	var listResp ipc.ListRegistrationsResponse
	_ = ipc.UnmarshalPayload(respEnv.Payload, &listResp)
	if listResp.Total != 2 || len(listResp.Registrations) != 2 {
		t.Fatalf("esperava 2 registros na lista, obteve %d", listResp.Total)
	}
}

func TestRegistrationHandler_UpdateSharedRules_RPC(t *testing.T) {
	router, svc := setupTestRPCEnvironment(t)
	ctx := context.Background()

	_, _ = svc.RegisterClient(ctx, "owner_1", "")

	reqPayload := ipc.UpdateSharedRulesRequest{
		ExpectedRevision: "0",
		Rules: []ipc.SharedRulePayload{
			{TargetScope: 0, Pattern: "client_*", MatchType: 2, AllowedActions: 15},
		},
	}
	reqEnv, _ := ipc.NewRequestEnvelope(ipc.MsgUpdateSharedRules, "owner_1", reqPayload)
	rawBytes, _ := json.Marshal(reqEnv)

	respBytes := router.Dispatch(context.Background(), rawBytes)
	var respEnv ipc.ResponseEnvelope
	_ = json.Unmarshal(respBytes, &respEnv)

	if respEnv.Status != ipc.ErrSuccess {
		t.Fatalf("esperava Status 0, obteve %d", respEnv.Status)
	}

	var rulesResp ipc.UpdateSharedRulesResponse
	_ = ipc.UnmarshalPayload(respEnv.Payload, &rulesResp)
	if rulesResp.AppliedRulesCount != 1 {
		t.Errorf("esperava 1 regra aplicada, obteve %d", rulesResp.AppliedRulesCount)
	}
}

func TestRegistrationHandler_ListSharedRulesReturnsOnlyRequestersRules(t *testing.T) {
	router, svc := setupTestRPCEnvironment(t)
	ctx := context.Background()
	for _, id := range []string{"owner_1", "owner_2"} {
		if _, err := svc.RegisterClient(ctx, id, ""); err != nil {
			t.Fatal(err)
		}
	}
	want := ipc.SharedRulePayload{TargetScope: 2, Pattern: "allowed-client", MatchType: 1, AllowedActions: 1}
	if _, err := svc.UpdateSharedRules(ctx, "owner_1", []ipc.SharedRulePayload{want}); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		owner string
		count int
	}{
		{"owner_1", 1},
		{"owner_2", 0},
	} {
		req, err := ipc.NewRequestEnvelope(ipc.MsgListSharedRules, tc.owner, nil)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		resp := router.DispatchEnvelope(ctx, raw)
		if resp.Status != ipc.ErrSuccess {
			t.Fatalf("listando %s: status %d", tc.owner, resp.Status)
		}
		var got ipc.ListSharedRulesResponse
		if err := ipc.UnmarshalPayload(resp.Payload, &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Rules) != tc.count || got.Rules == nil {
			t.Fatalf("regras de %s: %+v", tc.owner, got.Rules)
		}
		if tc.count == 1 && got.Rules[0] != want {
			t.Fatalf("regras de %s: %+v, esperava %+v", tc.owner, got.Rules[0], want)
		}
	}
}

func TestRegistrationHandler_StaleRulesCannotReplaceNewerRules(t *testing.T) {
	router, svc := setupTestRPCEnvironment(t)
	if _, err := svc.RegisterClient(context.Background(), "owner", ""); err != nil {
		t.Fatal(err)
	}
	dispatch := func(typ ipc.MessageType, payload any) *ipc.ResponseEnvelope {
		t.Helper()
		req, err := ipc.NewRequestEnvelope(typ, "owner", payload)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		return router.DispatchEnvelope(context.Background(), raw)
	}
	rules := []ipc.SharedRulePayload{{Pattern: "cliente-a", MatchType: 1, AllowedActions: 1},
		{Pattern: "cliente-b", MatchType: 1, AllowedActions: 1}}
	initial := dispatch(ipc.MsgListSharedRules, nil)
	var snapshot ipc.ListSharedRulesResponse
	if err := ipc.UnmarshalPayload(initial.Payload, &snapshot); err != nil || snapshot.Revision != "0" {
		t.Fatalf("revisão inicial: %+v, erro: %v", snapshot, err)
	}
	if resp := dispatch(ipc.MsgUpdateSharedRules, ipc.UpdateSharedRulesRequest{Rules: rules}); resp.Status != ipc.ErrInvalidFormat {
		t.Fatalf("cliente sem revisão: %+v", resp)
	}
	first := dispatch(ipc.MsgUpdateSharedRules, ipc.UpdateSharedRulesRequest{
		ExpectedRevision: snapshot.Revision, Rules: rules,
	})
	var saved ipc.UpdateSharedRulesResponse
	if err := ipc.UnmarshalPayload(first.Payload, &saved); err != nil || first.Status != 0 || saved.Revision == "0" || saved.Revision == "" {
		t.Fatalf("primeiro salvamento: %+v, revisão: %+v, erro: %v", first, saved, err)
	}
	if resp := dispatch(ipc.MsgUpdateSharedRules, ipc.UpdateSharedRulesRequest{
		ExpectedRevision: snapshot.Revision, Rules: rules[:1],
	}); resp.Status != ipc.ErrConflict {
		t.Fatalf("atualização antiga: %+v", resp)
	}
	current := dispatch(ipc.MsgListSharedRules, nil)
	if err := ipc.UnmarshalPayload(current.Payload, &snapshot); err != nil || snapshot.Revision != saved.Revision || len(snapshot.Rules) != 2 {
		t.Fatalf("lista depois do conflito: %+v, erro: %v", snapshot, err)
	}
	if resp := dispatch(ipc.MsgUpdateSharedRules, ipc.UpdateSharedRulesRequest{
		ExpectedRevision: snapshot.Revision, Rules: []ipc.SharedRulePayload{},
	}); resp.Status != ipc.ErrSuccess {
		t.Fatalf("remoção da lista atual: %+v", resp)
	}
	empty := dispatch(ipc.MsgListSharedRules, nil)
	if err := ipc.UnmarshalPayload(empty.Payload, &snapshot); err != nil || snapshot.Revision != "0" || len(snapshot.Rules) != 0 {
		t.Fatalf("lista depois da remoção: %+v, erro: %v", snapshot, err)
	}
}
