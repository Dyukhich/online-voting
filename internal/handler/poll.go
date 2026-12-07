package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"online-voting/internal/model"
	"online-voting/internal/storage"
)

// PollHandler обрабатывает HTTP-запросы REST API системы онлайн-голосования.
type PollHandler struct {
	store storage.PollStore
}

// NewPollHandler создаёт новый экземпляр обработчика опросов.
func NewPollHandler(store storage.PollStore) *PollHandler {
	return &PollHandler{store: store}
}

// RegisterRoutes регистрирует маршруты REST API в стандартном http.ServeMux (Go 1.22+).
func (h *PollHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/polls", h.ListPolls)
	mux.HandleFunc("GET /api/polls/{id}", h.GetPoll)
	mux.HandleFunc("POST /api/polls", h.CreatePoll)
	mux.HandleFunc("POST /api/polls/{id}/vote", h.CastVote)
	mux.HandleFunc("GET /api/polls/{id}/results", h.GetResults)
}

func (h *PollHandler) ListPolls(w http.ResponseWriter, r *http.Request) {
	polls, err := h.store.ListPolls()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Ошибка получения списка опросов")
		return
	}
	writeJSON(w, http.StatusOK, polls)
}

func (h *PollHandler) GetPoll(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	voterID := r.URL.Query().Get("voter_id")

	poll, err := h.store.GetPoll(id, voterID)
	if errors.Is(err, storage.ErrPollNotFound) {
		writeError(w, http.StatusNotFound, "Опрос не найден")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Ошибка загрузки опроса")
		return
	}
	writeJSON(w, http.StatusOK, poll)
}

func (h *PollHandler) CreatePoll(w http.ResponseWriter, r *http.Request) {
	var req model.CreatePollRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Некорректный формат JSON")
		return
	}

	req.Question = strings.TrimSpace(req.Question)
	req.Description = strings.TrimSpace(req.Description)

	cleanedOptions, errMsg := validateCreatePoll(req)
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}
	req.Options = cleanedOptions

	created, err := h.store.CreatePoll(req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Ошибка создания опроса")
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *PollHandler) CastVote(w http.ResponseWriter, r *http.Request) {
	pollID, ok := parseID(w, r)
	if !ok {
		return
	}

	var req model.VoteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Некорректный формат JSON")
		return
	}

	req.VoterID = strings.TrimSpace(req.VoterID)
	if req.OptionID <= 0 {
		writeError(w, http.StatusBadRequest, "Необходимо выбрать вариант ответа")
		return
	}
	if req.VoterID == "" {
		writeError(w, http.StatusBadRequest, "Отсутствует идентификатор участника голосования (voter_id)")
		return
	}

	results, err := h.store.CastVote(pollID, req.OptionID, req.VoterID)
	if errors.Is(err, storage.ErrPollNotFound) {
		writeError(w, http.StatusNotFound, "Опрос не найден")
		return
	}
	if errors.Is(err, storage.ErrOptionNotFound) {
		writeError(w, http.StatusBadRequest, "Указанный вариант ответа не принадлежит этому опросу")
		return
	}
	if errors.Is(err, storage.ErrAlreadyVoted) {
		writeError(w, http.StatusConflict, "Вы уже проголосовали в этом опросе")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Ошибка сохранения голоса")
		return
	}
	writeJSON(w, http.StatusOK, results)
}

func (h *PollHandler) GetResults(w http.ResponseWriter, r *http.Request) {
	pollID, ok := parseID(w, r)
	if !ok {
		return
	}

	results, err := h.store.GetResults(pollID)
	if errors.Is(err, storage.ErrPollNotFound) {
		writeError(w, http.StatusNotFound, "Опрос не найден")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Ошибка получения результатов голосования")
		return
	}
	writeJSON(w, http.StatusOK, results)
}

func validateCreatePoll(req model.CreatePollRequest) ([]string, string) {
	if req.Question == "" {
		return nil, "Текст вопроса обязателен для заполнения"
	}
	if len([]rune(req.Question)) > 200 {
		return nil, "Текст вопроса не должен превышать 200 символов"
	}

	seen := make(map[string]bool)
	cleaned := make([]string, 0, len(req.Options))
	for _, raw := range req.Options {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if seen[key] {
			return nil, "Варианты ответа не должны дублироваться"
		}
		seen[key] = true
		cleaned = append(cleaned, trimmed)
	}

	if len(cleaned) < 2 {
		return nil, "Необходимо указать минимум 2 непустых варианта ответа"
	}
	if len(cleaned) > 10 {
		return nil, "Максимальное количество вариантов ответа — 10"
	}
	return cleaned, ""
}

func parseID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	rawID := r.PathValue("id")
	id, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "Некорректный идентификатор опроса")
		return 0, false
	}
	return id, true
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
