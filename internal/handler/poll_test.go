package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"online-voting/internal/model"
	"online-voting/internal/storage"
)

// setupTestServer создаёт изолированную БД SQLite в памяти и HTTP-роутер для тестов.
func setupTestServer(t *testing.T) (*http.ServeMux, func()) {
	t.Helper()
	store, err := storage.NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatalf("не удалось инициализировать тестовую БД: %v", err)
	}
	mux := http.NewServeMux()
	h := NewPollHandler(store)
	h.RegisterRoutes(mux)

	return mux, func() {
		_ = store.Close()
	}
}

func TestListPolls(t *testing.T) {
	mux, cleanup := setupTestServer(t)
	defer cleanup()

	req := httptest.NewRequest(http.MethodGet, "/api/polls", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("ожидался статус 200, получен %d", rec.Code)
	}

	var polls []model.PollSummary
	if err := json.NewDecoder(rec.Body).Decode(&polls); err != nil {
		t.Fatalf("ошибка декодирования JSON: %v", err)
	}
	if len(polls) < 3 {
		t.Fatalf("ожидалось не менее 3 предзаполненных опросов, получено %d", len(polls))
	}
	if polls[0].TotalVotes != 30 {
		t.Errorf("для контрольного опроса ожидалось 30 голосов (8+12+4+6), получено %d", polls[0].TotalVotes)
	}
}

func TestGetPollAndNotFound(t *testing.T) {
	mux, cleanup := setupTestServer(t)
	defer cleanup()

	req := httptest.NewRequest(http.MethodGet, "/api/polls/1?voter_id=student-1", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("ожидался статус 200, получен %d", rec.Code)
	}

	var detail model.PollDetail
	if err := json.NewDecoder(rec.Body).Decode(&detail); err != nil {
		t.Fatalf("ошибка декодирования JSON: %v", err)
	}
	if len(detail.Options) != 4 || detail.HasVoted {
		t.Errorf("ожидалось 4 варианта и has_voted=false, получено: len=%d has_voted=%v", len(detail.Options), detail.HasVoted)
	}

	req404 := httptest.NewRequest(http.MethodGet, "/api/polls/999", nil)
	rec404 := httptest.NewRecorder()
	mux.ServeHTTP(rec404, req404)
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("ожидался статус 404, получен %d", rec404.Code)
	}
}

func TestCastVoteSuccessAndResultsUpdate(t *testing.T) {
	mux, cleanup := setupTestServer(t)
	defer cleanup()

	// Голосуем за Python (option_id = 2 в первом опросе; было 12 голосов -> должно стать 13)
	body := `{"option_id": 2, "voter_id": "voter-alpha"}`
	req := httptest.NewRequest(http.MethodPost, "/api/polls/1/vote", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("ожидался статус 200, получен %d: %s", rec.Code, rec.Body.String())
	}

	var results model.PollResults
	if err := json.NewDecoder(rec.Body).Decode(&results); err != nil {
		t.Fatalf("ошибка декодирования JSON: %v", err)
	}
	if results.TotalVotes != 31 {
		t.Errorf("ожидалось 31 голос всего, получено %d", results.TotalVotes)
	}
	if results.Options[1].Text != "Python" || results.Options[1].VotesCount != 13 {
		t.Errorf("для Python ожидалось 13 голосов, получено: %+v", results.Options[1])
	}
}

func TestCastVoteDuplicateConflict(t *testing.T) {
	mux, cleanup := setupTestServer(t)
	defer cleanup()

	body := `{"option_id": 1, "voter_id": "voter-dup"}`
	req1 := httptest.NewRequest(http.MethodPost, "/api/polls/1/vote", bytes.NewBufferString(body))
	rec1 := httptest.NewRecorder()
	mux.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("первый голос должен быть принят (200), получен %d", rec1.Code)
	}

	// Повторная попытка тем же voter_id в том же опросе -> 409 Conflict
	req2 := httptest.NewRequest(http.MethodPost, "/api/polls/1/vote", bytes.NewBufferString(`{"option_id": 2, "voter_id": "voter-dup"}`))
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusConflict {
		t.Fatalf("ожидался статус 409 Conflict при повторном голосовании, получен %d", rec2.Code)
	}
}

func TestCastVoteInvalidOptionForPoll(t *testing.T) {
	mux, cleanup := setupTestServer(t)
	defer cleanup()

	// Вариант с ID = 5 принадлежит второму опросу, а не первому
	body := `{"option_id": 5, "voter_id": "voter-bad-opt"}`
	req := httptest.NewRequest(http.MethodPost, "/api/polls/1/vote", bytes.NewBufferString(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("ожидался статус 400 при чужом option_id, получен %d", rec.Code)
	}
}

func TestCastVoteMissingVoterID(t *testing.T) {
	mux, cleanup := setupTestServer(t)
	defer cleanup()

	req := httptest.NewRequest(http.MethodPost, "/api/polls/1/vote", bytes.NewBufferString(`{"option_id": 1, "voter_id": ""}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("ожидался статус 400 при пустом voter_id, получен %d", rec.Code)
	}
}

func TestCreatePollSuccessAndZeroVotesPercentage(t *testing.T) {
	mux, cleanup := setupTestServer(t)
	defer cleanup()

	payload := `{
		"question": "Любимая ОС для разработки?",
		"description": "Короткий опрос группы",
		"options": ["Windows", "Linux", "macOS"]
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/polls", bytes.NewBufferString(payload))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("ожидался статус 201, получен %d: %s", rec.Code, rec.Body.String())
	}

	var created model.PollDetail
	if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
		t.Fatalf("ошибка декодирования JSON: %v", err)
	}
	if len(created.Options) != 3 || created.TotalVotes != 0 {
		t.Fatalf("некорректная структура созданного опроса: %+v", created)
	}

	// Проверяем GET /api/polls/{id}/results при 0 голосах (защита от деления на ноль / NaN)
	reqRes := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/polls/%d/results", created.ID), nil)
	recRes := httptest.NewRecorder()
	mux.ServeHTTP(recRes, reqRes)

	if recRes.Code != http.StatusOK {
		t.Fatalf("ожидался статус 200 для результатов нового опроса, получен %d", recRes.Code)
	}
	var res model.PollResults
	if err := json.NewDecoder(recRes.Body).Decode(&res); err != nil {
		t.Fatalf("ошибка декодирования JSON результатов: %v", err)
	}
	for _, opt := range res.Options {
		if opt.Percentage != 0 {
			t.Errorf("при 0 голосов процент должен быть 0, получено %v", opt.Percentage)
		}
	}
}

func TestCreatePollValidationErrors(t *testing.T) {
	mux, cleanup := setupTestServer(t)
	defer cleanup()

	// Меньше 2 вариантов
	req1 := httptest.NewRequest(http.MethodPost, "/api/polls", bytes.NewBufferString(`{"question": "Тест?", "options": ["Один"]}`))
	rec1 := httptest.NewRecorder()
	mux.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusBadRequest {
		t.Fatalf("ожидался статус 400 при < 2 вариантов, получен %d", rec1.Code)
	}

	// Дублирующиеся варианты (без учёта регистра)
	req2 := httptest.NewRequest(http.MethodPost, "/api/polls", bytes.NewBufferString(`{"question": "Тест?", "options": ["Go", "go"]}`))
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusBadRequest {
		t.Fatalf("ожидался статус 400 при дубликатах вариантов, получен %d", rec2.Code)
	}
}

func TestGetResultsExactPercentages(t *testing.T) {
	mux, cleanup := setupTestServer(t)
	defer cleanup()

	req := httptest.NewRequest(http.MethodGet, "/api/polls/1/results", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("ожидался статус 200, получен %d", rec.Code)
	}

	var res model.PollResults
	if err := json.NewDecoder(rec.Body).Decode(&res); err != nil {
		t.Fatalf("ошибка декодирования JSON: %v", err)
	}
	// Python: 12 из 30 = 40.0%
	if res.Options[1].Percentage != 40.0 {
		t.Errorf("для Python (12/30) ожидалось 40.0%%, получено %.1f%%", res.Options[1].Percentage)
	}
}

func TestReliability1000Requests(t *testing.T) {
	mux, cleanup := setupTestServer(t)
	defer cleanup()

	const totalRequests = 1000
	failures := 0

	for i := 0; i < totalRequests; i++ {
		var req *http.Request
		switch i % 3 {
		case 0:
			req = httptest.NewRequest(http.MethodGet, "/api/polls", nil)
		case 1:
			body := fmt.Sprintf(`{"option_id": %d, "voter_id": "load-voter-%d"}`, (i%4)+1, i)
			req = httptest.NewRequest(http.MethodPost, "/api/polls/1/vote", bytes.NewBufferString(body))
			req.Header.Set("Content-Type", "application/json")
		case 2:
			req = httptest.NewRequest(http.MethodGet, "/api/polls/1/results", nil)
		}

		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code >= http.StatusInternalServerError {
			failures++
		}
	}

	reliability := float64(totalRequests-failures) / float64(totalRequests) * 100.0
	t.Logf("Выполнено %d запросов, отказов (5xx): %d, безотказность: %.2f%%", totalRequests, failures, reliability)
	if reliability < 99.0 {
		t.Fatalf("вероятность безотказной работы %.2f%% ниже требуемых 99%%", reliability)
	}
}
