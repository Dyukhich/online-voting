// Клиентский модуль взаимодействия с REST API «Онлайн-голосование»
function getOrCreateVoterId() {
  const key = "online_voting_voter_id";
  let id = localStorage.getItem(key);
  if (!id) {
    id = (crypto.randomUUID && crypto.randomUUID()) || `voter-${Date.now()}-${Math.random().toString(36).slice(2)}`;
    localStorage.setItem(key, id);
  }
  return id;
}

const VOTER_ID = getOrCreateVoterId();

const ApiClient = {
  async request(url, options = {}) {
    const response = await fetch(url, {
      headers: { "Content-Type": "application/json; charset=utf-8" },
      ...options,
    });
    const data = await response.json().catch(() => ({}));
    if (!response.ok) {
      throw new Error(data.error || `Ошибка сервера (код ${response.status})`);
    }
    return data;
  },

  listPolls() {
    return this.request("/api/polls");
  },

  getPoll(id) {
    return this.request(`/api/polls/${id}?voter_id=${encodeURIComponent(VOTER_ID)}`);
  },

  getResults(id) {
    return this.request(`/api/polls/${id}/results`);
  },

  castVote(pollId, optionId) {
    return this.request(`/api/polls/${pollId}/vote`, {
      method: "POST",
      body: JSON.stringify({ option_id: Number(optionId), voter_id: VOTER_ID }),
    });
  },

  createPoll(payload) {
    return this.request("/api/polls", {
      method: "POST",
      body: JSON.stringify(payload),
    });
  },
};

const state = {
  currentPoll: null,
  showResultsOnly: false,
  projectorMode: false,
  projectorTimer: null,
};

const pollsListView = document.getElementById("pollsListView");
const pollDetailView = document.getElementById("pollDetailView");
const pollsGrid = document.getElementById("pollsGrid");
const listBanner = document.getElementById("listBanner");
const pollDetailCard = document.getElementById("pollDetailCard");

const createModal = document.getElementById("createModal");
const createPollForm = document.getElementById("createPollForm");
const optionsContainer = document.getElementById("optionsContainer");
const createFormError = document.getElementById("createFormError");

function escapeHtml(str) {
  return String(str)
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
}

function showBanner(el, msg, type = "info") {
  el.textContent = msg;
  el.className = `banner banner-${type}`;
}

function hideBanner(el) {
  el.className = "banner hidden";
}

function stopProjectorMode() {
  state.projectorMode = false;
  if (state.projectorTimer) {
    clearInterval(state.projectorTimer);
    state.projectorTimer = null;
  }
  document.body.classList.remove("projector-mode");
}

function toggleProjectorMode() {
  if (state.projectorMode) {
    stopProjectorMode();
    renderPollDetail();
    return;
  }
  state.projectorMode = true;
  document.body.classList.add("projector-mode");
  renderPollDetail("Режим проектора включён: результаты обновляются каждые 3 сек.", "info");

  state.projectorTimer = setInterval(async () => {
    if (!state.currentPoll || !state.projectorMode) return;
    try {
      const res = await ApiClient.getResults(state.currentPoll.id);
      state.currentPoll.options = res.options;
      state.currentPoll.total_votes = res.total_votes;
      renderPollDetail("Режим проектора: автообновление каждые 3 сек.", "info");
    } catch (_) {
      // Игнорируем разовый сбой сети, следующая попытка через 3 сек.
    }
  }, 3000);
}

async function loadPollsList() {
  hideBanner(listBanner);
  pollsGrid.innerHTML = "<p>Загрузка опросов...</p>";
  try {
    const polls = await ApiClient.listPolls();
    if (!polls.length) {
      pollsGrid.innerHTML = "";
      showBanner(listBanner, "Пока нет активных опросов. Создайте первый!", "info");
      return;
    }
    pollsGrid.innerHTML = polls
      .map(
        (p) => `
      <article class="poll-card" data-id="${p.id}">
        <div>
          <h3>${escapeHtml(p.question)}</h3>
          ${p.description ? `<p class="poll-desc">${escapeHtml(p.description)}</p>` : ""}
        </div>
        <div class="poll-meta">
          <span>Вариантов: ${p.options_count}</span>
          <span class="votes-pill">Голосов: ${p.total_votes}</span>
        </div>
      </article>`
      )
      .join("");

    pollsGrid.querySelectorAll(".poll-card").forEach((card) => {
      card.addEventListener("click", () => openPoll(card.dataset.id));
    });
  } catch (err) {
    pollsGrid.innerHTML = "";
    showBanner(listBanner, `Ошибка загрузки: ${err.message}`, "error");
  }
}

async function openPoll(id) {
  stopProjectorMode();
  try {
    const poll = await ApiClient.getPoll(id);
    state.currentPoll = poll;
    state.showResultsOnly = poll.has_voted;
    renderPollDetail();
    pollsListView.classList.add("hidden");
    pollDetailView.classList.remove("hidden");
  } catch (err) {
    showBanner(listBanner, err.message, "error");
    loadPollsList();
  }
}

function renderPollDetail(feedbackMessage = "", feedbackType = "info") {
  const p = state.currentPoll;
  const maxVotes = Math.max(0, ...p.options.map((o) => o.votes_count));

  const voteFormHtml = `
    <form id="voteForm">
      <div class="vote-options">
        ${p.options
          .map(
            (opt) => `
          <label class="vote-option-label">
            <input type="radio" name="option_id" value="${opt.id}" required />
            <span>${escapeHtml(opt.text)}</span>
          </label>`
          )
          .join("")}
      </div>
      <div id="detailBanner" class="banner ${feedbackMessage ? `banner-${feedbackType}` : "hidden"}">${escapeHtml(feedbackMessage)}</div>
      <div class="detail-footer">
        <button type="submit" class="btn btn-primary">Отправить голос</button>
        <button type="button" id="toggleResultsBtn" class="btn btn-ghost">Посмотреть результаты (${p.total_votes})</button>
      </div>
    </form>`;

  const resultsHtml = `
    <div id="detailBanner" class="banner ${feedbackMessage ? `banner-${feedbackType}` : "hidden"}">${escapeHtml(feedbackMessage)}</div>
    <div class="results-list">
      ${p.options
        .map((opt) => {
          const isLeader = maxVotes > 0 && opt.votes_count === maxVotes;
          const isMyChoice = p.voted_option_id === opt.id;
          return `
          <div class="result-item">
            <div class="result-row-top">
              <span>
                ${escapeHtml(opt.text)}
                ${isMyChoice ? '<span class="result-voted-tag">Ваш выбор</span>' : ""}
              </span>
              <span>${opt.votes_count} (${opt.percentage}%)</span>
            </div>
            <div class="bar-track">
              <div class="bar-fill ${isLeader ? "is-leader" : ""}" style="width: ${opt.percentage}%"></div>
            </div>
          </div>`;
        })
        .join("")}
    </div>
    <div class="detail-footer">
      <strong>Всего проголосовало: ${p.total_votes}</strong>
      <div class="footer-actions">
        <button type="button" id="projectorBtn" class="btn btn-success">
          ${state.projectorMode ? "Выйти из режима проектора" : "Режим проектора (Live)"}
        </button>
        <button type="button" id="refreshResultsBtn" class="btn btn-ghost">Обновить результаты</button>
        ${!p.has_voted && !state.projectorMode ? '<button type="button" id="backToVoteBtn" class="btn btn-primary">Перейти к голосованию</button>' : ""}
      </div>
    </div>`;

  pollDetailCard.innerHTML = `
    <h2>${escapeHtml(p.question)}</h2>
    <p class="detail-sub">${escapeHtml(p.description || "Выберите один из вариантов ответа ниже.")}</p>
    ${state.showResultsOnly ? resultsHtml : voteFormHtml}
  `;

  const voteForm = document.getElementById("voteForm");
  if (voteForm) {
    voteForm.addEventListener("submit", async (e) => {
      e.preventDefault();
      const selected = voteForm.querySelector('input[name="option_id"]:checked');
      if (!selected) return;
      try {
        const res = await ApiClient.castVote(p.id, selected.value);
        state.currentPoll.options = res.options;
        state.currentPoll.total_votes = res.total_votes;
        state.currentPoll.has_voted = true;
        state.currentPoll.voted_option_id = Number(selected.value);
        state.showResultsOnly = true;
        renderPollDetail("Ваш голос успешно учтён!", "success");
      } catch (err) {
        renderPollDetail(err.message, "error");
      }
    });
  }

  const toggleResultsBtn = document.getElementById("toggleResultsBtn");
  if (toggleResultsBtn) {
    toggleResultsBtn.addEventListener("click", async () => {
      try {
        const res = await ApiClient.getResults(p.id);
        state.currentPoll.options = res.options;
        state.currentPoll.total_votes = res.total_votes;
        state.showResultsOnly = true;
        renderPollDetail();
      } catch (err) {
        renderPollDetail(err.message, "error");
      }
    });
  }

  const projectorBtn = document.getElementById("projectorBtn");
  if (projectorBtn) {
    projectorBtn.addEventListener("click", toggleProjectorMode);
  }

  const refreshResultsBtn = document.getElementById("refreshResultsBtn");
  if (refreshResultsBtn) {
    refreshResultsBtn.addEventListener("click", async () => {
      try {
        const res = await ApiClient.getResults(p.id);
        state.currentPoll.options = res.options;
        state.currentPoll.total_votes = res.total_votes;
        renderPollDetail("Результаты обновлены.", "info");
      } catch (err) {
        renderPollDetail(err.message, "error");
      }
    });
  }

  const backToVoteBtn = document.getElementById("backToVoteBtn");
  if (backToVoteBtn) {
    backToVoteBtn.addEventListener("click", () => {
      stopProjectorMode();
      state.showResultsOnly = false;
      renderPollDetail();
    });
  }
}

document.getElementById("backToListBtn").addEventListener("click", () => {
  stopProjectorMode();
  pollDetailView.classList.add("hidden");
  pollsListView.classList.remove("hidden");
  loadPollsList();
});

document.getElementById("refreshListBtn").addEventListener("click", loadPollsList);

// --- Создание нового опроса ---
function addOptionInput(placeholder = "Вариант ответа") {
  if (optionsContainer.children.length >= 10) return;
  const row = document.createElement("div");
  row.className = "option-input-row";
  row.innerHTML = `
    <input type="text" name="option" placeholder="${placeholder}" />
    <button type="button" class="btn btn-ghost" title="Удалить вариант">✕</button>
  `;
  row.querySelector("button").addEventListener("click", () => {
    if (optionsContainer.children.length > 2) row.remove();
  });
  optionsContainer.appendChild(row);
}

function openCreateModal() {
  hideBanner(createFormError);
  createPollForm.reset();
  optionsContainer.innerHTML = "";
  addOptionInput("Вариант 1 (например, C++)");
  addOptionInput("Вариант 2 (например, Python)");
  addOptionInput("Вариант 3 (необязательно)");
  createModal.classList.remove("hidden");
}

function closeCreateModal() {
  createModal.classList.add("hidden");
}

document.getElementById("openCreateModalBtn").addEventListener("click", openCreateModal);
document.getElementById("closeCreateModalBtn").addEventListener("click", closeCreateModal);
document.getElementById("cancelCreateBtn").addEventListener("click", closeCreateModal);
createModal.querySelector(".modal-backdrop").addEventListener("click", closeCreateModal);
document.getElementById("addOptionFieldBtn").addEventListener("click", () => {
  addOptionInput(`Вариант ${optionsContainer.children.length + 1}`);
});

createPollForm.addEventListener("submit", async (e) => {
  e.preventDefault();
  hideBanner(createFormError);

  const question = document.getElementById("questionInput").value;
  const description = document.getElementById("descriptionInput").value;
  const options = Array.from(optionsContainer.querySelectorAll('input[name="option"]'))
    .map((el) => el.value.trim())
    .filter((v) => v !== "");

  try {
    await ApiClient.createPoll({ question, description, options });
    closeCreateModal();
    await loadPollsList();
    showBanner(listBanner, "Новый опрос успешно создан!", "success");
  } catch (err) {
    showBanner(createFormError, err.message, "error");
  }
});

// Первичная загрузка
loadPollsList();
