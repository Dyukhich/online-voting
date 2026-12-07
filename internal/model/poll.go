package model

// Option представляет вариант ответа внутри опроса.
type Option struct {
	ID         int64   `json:"id"`
	PollID     int64   `json:"poll_id,omitempty"`
	Text       string  `json:"text"`
	VotesCount int     `json:"votes_count"`
	Percentage float64 `json:"percentage"`
}

// PollSummary — краткая карточка опроса для списка.
type PollSummary struct {
	ID           int64  `json:"id"`
	Question     string `json:"question"`
	Description  string `json:"description"`
	OptionsCount int    `json:"options_count"`
	TotalVotes   int    `json:"total_votes"`
}

// PollDetail — полная информация об опросе с вариантами и статусом голосования клиента.
type PollDetail struct {
	ID            int64    `json:"id"`
	Question      string   `json:"question"`
	Description   string   `json:"description"`
	Options       []Option `json:"options"`
	TotalVotes    int      `json:"total_votes"`
	HasVoted      bool     `json:"has_voted"`
	VotedOptionID *int64   `json:"voted_option_id,omitempty"`
}

// PollResults — результаты голосования по конкретному опросу.
type PollResults struct {
	PollID     int64    `json:"poll_id"`
	Question   string   `json:"question"`
	TotalVotes int      `json:"total_votes"`
	Options    []Option `json:"options"`
}

// CreatePollRequest — тело запроса POST /api/polls.
type CreatePollRequest struct {
	Question    string   `json:"question"`
	Description string   `json:"description"`
	Options     []string `json:"options"`
}

// VoteRequest — тело запроса POST /api/polls/{id}/vote.
type VoteRequest struct {
	OptionID int64  `json:"option_id"`
	VoterID  string `json:"voter_id"`
}
