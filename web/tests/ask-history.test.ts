import { create } from "@bufbuild/protobuf";
import { timestampDate, timestampFromDate } from "@bufbuild/protobuf/wkt";
import { beforeEach, describe, expect, it } from "vitest";
import {
  ASK_HISTORY_STORAGE_KEY,
  type AskConversation,
  type AskTurn,
  askConversationFromProto,
  askConversationId,
  askConversationName,
  askProjectFromProto,
  askTurnToProto,
  clearLegacyAskState,
  historyFromTurns,
  isLocalConversationId,
  loadLegacyAskState,
  MAX_HISTORY_TURNS,
  MAX_SAVED_CONVERSATIONS,
  sortAskConversations,
} from "@/lib/ask-history";
import {
  AskConclusionSchema,
  AskConversationSchema,
  AskConversationTurnSchema,
  AskEvidenceSchema,
  AskProjectSchema,
  AskStatus,
} from "@/types/proto/api/ask_service_pb";

const createTime = timestampFromDate(new Date(Date.UTC(2026, 0, 5, 8, 0, 0)));

const makeEvidence = () =>
  create(AskEvidenceSchema, {
    number: 1,
    memo: "memos/abc",
    snippet: "kyoto temples",
    createTime,
    tags: ["travel"],
    sources: ["vector", "keyword"],
    vectorRank: 1,
    keywordRank: 2,
    score: 0.25,
  });

const makeTurn = (overrides: Partial<AskTurn> = {}): AskTurn => ({
  id: 1,
  question: "Where did I go?",
  evidence: [makeEvidence()],
  answer: "Kyoto [1].",
  conclusion: create(AskConclusionSchema, { status: AskStatus.ANSWERED, citedNumbers: [1] }),
  pending: false,
  stopped: false,
  ...overrides,
});

const makeConversation = (id: string, overrides: Partial<AskConversation> = {}): AskConversation => ({
  id,
  topic: "",
  project: "",
  createdAt: 100,
  updatedAt: 100,
  turns: [makeTurn()],
  ...overrides,
});

const legacyStoredTurn = (overrides: Record<string, unknown> = {}) => ({
  id: 1,
  question: "Where did I go?",
  evidence: [
    {
      number: 1,
      memo: "memos/abc",
      snippet: "kyoto temples",
      createTime: "2026-01-05T08:00:00.000Z",
      tags: ["travel"],
      sources: ["vector", "keyword"],
      vectorRank: 1,
      keywordRank: 2,
      score: 0.25,
    },
  ],
  answer: "Kyoto [1].",
  conclusion: { status: AskStatus.ANSWERED, citedNumbers: [1] },
  stopped: false,
  ...overrides,
});

describe("ask legacy history storage", () => {
  beforeEach(() => {
    window.localStorage.clear();
  });

  it("loads conversations with evidence timestamps and conclusions", () => {
    window.localStorage.setItem(
      ASK_HISTORY_STORAGE_KEY,
      JSON.stringify({
        activeId: "one",
        conversations: [{ id: "one", createdAt: 100, updatedAt: 200, turns: [legacyStoredTurn()] }],
      }),
    );

    const loaded = loadLegacyAskState();
    expect(loaded.activeId).toBe("one");
    expect(loaded.conversations).toHaveLength(1);
    const turn = loaded.conversations[0].turns[0];
    expect(turn).toMatchObject({
      id: 1,
      question: "Where did I go?",
      answer: "Kyoto [1].",
      pending: false,
      stopped: false,
    });
    expect(turn.conclusion?.status).toBe(AskStatus.ANSWERED);
    expect(turn.conclusion?.citedNumbers).toEqual([1]);
    expect(turn.evidence[0]).toMatchObject({
      number: 1,
      memo: "memos/abc",
      snippet: "kyoto temples",
      tags: ["travel"],
      sources: ["vector", "keyword"],
      vectorRank: 1,
      keywordRank: 2,
      score: 0.25,
    });
    expect(timestampDate(turn.evidence[0].createTime!).toISOString()).toBe("2026-01-05T08:00:00.000Z");
  });

  it("returns an empty state for unreadable stored data", () => {
    window.localStorage.setItem(ASK_HISTORY_STORAGE_KEY, "{not json");
    expect(loadLegacyAskState()).toEqual({ activeId: null, conversations: [] });

    window.localStorage.setItem(ASK_HISTORY_STORAGE_KEY, JSON.stringify({ conversations: [{ id: "bad", turns: "oops" }, null] }));
    expect(loadLegacyAskState()).toEqual({ activeId: null, conversations: [] });
  });

  it("drops unreadable evidence and turns and falls back to the most recent conversation", () => {
    window.localStorage.setItem(
      ASK_HISTORY_STORAGE_KEY,
      JSON.stringify({
        activeId: "missing",
        conversations: [
          {
            id: "older",
            createdAt: 1,
            updatedAt: 10,
            turns: [{ id: 1, question: " older ", answer: "a", evidence: [{ bad: true }], stopped: true }],
          },
          { id: "empty", createdAt: 1, updatedAt: 50, turns: [{}] },
          {
            id: "recent",
            createdAt: 1,
            updatedAt: 20,
            turns: [{ id: 3, question: "recent", answer: "b", evidence: [], stopped: false }],
          },
        ],
      }),
    );

    const loaded = loadLegacyAskState();
    expect(loaded.conversations.map((conversation) => conversation.id)).toEqual(["recent", "older"]);
    expect(loaded.activeId).toBe("recent");
    expect(loaded.conversations[1].turns[0]).toMatchObject({ question: "older", evidence: [], pending: false, stopped: true });
  });

  it("keeps only the most recently updated conversations", () => {
    const conversations = Array.from({ length: MAX_SAVED_CONVERSATIONS + 3 }, (_, index) => ({
      id: `conversation-${index}`,
      createdAt: 1,
      updatedAt: index,
      turns: [{ id: 1, question: `question ${index}`, answer: "a", evidence: [], stopped: false }],
    }));
    window.localStorage.setItem(ASK_HISTORY_STORAGE_KEY, JSON.stringify({ activeId: "conversation-0", conversations }));

    const loaded = loadLegacyAskState();
    expect(loaded.conversations).toHaveLength(MAX_SAVED_CONVERSATIONS);
    expect(loaded.conversations[0].id).toBe(`conversation-${MAX_SAVED_CONVERSATIONS + 2}`);
    expect(loaded.conversations.map((conversation) => conversation.id)).not.toContain("conversation-0");
    expect(loaded.activeId).toBe(`conversation-${MAX_SAVED_CONVERSATIONS + 2}`);
  });

  it("clears the browser copy once it has been uploaded", () => {
    window.localStorage.setItem(ASK_HISTORY_STORAGE_KEY, "{}");
    clearLegacyAskState();
    expect(window.localStorage.getItem(ASK_HISTORY_STORAGE_KEY)).toBeNull();
  });
});

describe("ask resource helpers", () => {
  it("names conversations and recognizes unsaved local ids", () => {
    expect(askConversationName("abc")).toBe("askConversations/abc");
    expect(askConversationId("askConversations/abc")).toBe("abc");
    expect(isLocalConversationId("local:123")).toBe(true);
    expect(isLocalConversationId("abc")).toBe(false);
  });

  it("maps a conversation resource including turns, evidence and conclusions", () => {
    const conversation = askConversationFromProto(
      create(AskConversationSchema, {
        name: "askConversations/abc",
        topic: "travel",
        project: "askProjects/p1",
        turns: [
          create(AskConversationTurnSchema, {
            question: "Where did I go?",
            answer: "Kyoto [1].",
            evidence: [makeEvidence()],
            conclusion: create(AskConclusionSchema, { status: AskStatus.ANSWERED, citedNumbers: [1] }),
          }),
          create(AskConversationTurnSchema, { question: "Failed", error: "provider unavailable" }),
        ],
        createTime: timestampFromDate(new Date(Date.UTC(2026, 0, 5, 8, 0, 0))),
        updateTime: timestampFromDate(new Date(Date.UTC(2026, 0, 6, 9, 30, 0))),
      }),
    );

    expect(conversation).toMatchObject({
      id: "abc",
      topic: "travel",
      project: "askProjects/p1",
      createdAt: Date.UTC(2026, 0, 5, 8, 0, 0),
      updatedAt: Date.UTC(2026, 0, 6, 9, 30, 0),
    });
    expect(conversation.turns.map((turn) => turn.id)).toEqual([1, 2]);
    expect(conversation.turns[0]).toMatchObject({ question: "Where did I go?", answer: "Kyoto [1].", pending: false, stopped: false });
    expect(conversation.turns[0].conclusion?.status).toBe(AskStatus.ANSWERED);
    expect(timestampDate(conversation.turns[0].evidence[0].createTime!).toISOString()).toBe("2026-01-05T08:00:00.000Z");
    expect(conversation.turns[1]).toMatchObject({ question: "Failed", error: "provider unavailable", pending: false });
  });

  it("stores a pending turn as stopped", () => {
    const stored = askTurnToProto(makeTurn({ pending: true, question: "Still streaming", answer: "Partial" }));
    expect(stored).toMatchObject({ question: "Still streaming", answer: "Partial", stopped: true });
    expect(stored.evidence).toHaveLength(1);
    expect(stored.conclusion?.citedNumbers).toEqual([1]);

    const stopped = askTurnToProto(makeTurn({ stopped: true, error: "interrupted" }));
    expect(stopped).toMatchObject({ stopped: true, error: "interrupted" });
  });

  it("maps a project resource", () => {
    const project = askProjectFromProto(
      create(AskProjectSchema, {
        name: "askProjects/p1",
        title: "Trip",
        memory: "- likes coffee",
        createTime: timestampFromDate(new Date(Date.UTC(2026, 0, 1, 0, 0, 0))),
        updateTime: timestampFromDate(new Date(Date.UTC(2026, 0, 2, 0, 0, 0))),
      }),
    );
    expect(project).toEqual({
      name: "askProjects/p1",
      title: "Trip",
      memory: "- likes coffee",
      createdAt: Date.UTC(2026, 0, 1, 0, 0, 0),
      updatedAt: Date.UTC(2026, 0, 2, 0, 0, 0),
    });
  });

  it("sorts conversations by latest update without mutating the input", () => {
    const conversations = [
      makeConversation("older", { updatedAt: 10 }),
      makeConversation("newer", { updatedAt: 30 }),
      makeConversation("middle", { updatedAt: 20 }),
    ];
    expect(sortAskConversations(conversations).map((conversation) => conversation.id)).toEqual(["newer", "middle", "older"]);
    expect(conversations.map((conversation) => conversation.id)).toEqual(["older", "newer", "middle"]);
  });
});

describe("historyFromTurns", () => {
  it("keeps recent completed answers and drops incomplete turns", () => {
    const turns = [
      makeTurn({ id: 1, question: " one ", answer: " answer one ", evidence: [] }),
      makeTurn({ id: 2, question: "failed", answer: "partial", error: "provider unavailable" }),
      makeTurn({ id: 3, question: "stopped", answer: "partial", stopped: true }),
      makeTurn({ id: 4, question: "pending", answer: "partial", pending: true }),
      makeTurn({ id: 5, question: "empty", answer: "   " }),
      makeTurn({ id: 6, question: "two", answer: "answer two" }),
    ];

    expect(historyFromTurns(turns)).toEqual([
      { question: "one", answer: "answer one" },
      { question: "two", answer: "answer two" },
    ]);
  });

  it("keeps only the latest turns", () => {
    const turns = Array.from({ length: MAX_HISTORY_TURNS + 2 }, (_, index) =>
      makeTurn({ id: index + 1, question: `question ${index}`, answer: `answer ${index}` }),
    );

    const history = historyFromTurns(turns);
    expect(history).toHaveLength(MAX_HISTORY_TURNS);
    expect(history[0]).toEqual({ question: "question 2", answer: "answer 2" });
    expect(history[history.length - 1]).toEqual({
      question: `question ${MAX_HISTORY_TURNS + 1}`,
      answer: `answer ${MAX_HISTORY_TURNS + 1}`,
    });
  });
});
