import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import {
  type AskConclusion,
  AskConclusionSchema,
  type AskConversation as AskConversationProto,
  type AskConversationTurn,
  AskConversationTurnSchema,
  type AskEvidence,
  AskEvidenceSchema,
  type AskProject as AskProjectProto,
} from "@/types/proto/api/ask_service_pb";

export interface AskTurn {
  id: number;
  question: string;
  evidence: AskEvidence[];
  answer: string;
  conclusion?: AskConclusion;
  pending: boolean;
  stopped: boolean;
  error?: string;
}

export interface AskConversation {
  /** The conversation's UID, or a local id while it has not been saved yet. */
  id: string;
  /** The topic that groups the conversation in the sidebar; empty when untagged. */
  topic: string;
  /** The resource name of the project the conversation belongs to; empty when none. */
  project: string;
  createdAt: number;
  updatedAt: number;
  turns: AskTurn[];
}

export interface AskProject {
  /** The project's resource name, such as "askProjects/{uid}". */
  name: string;
  title: string;
  memory: string;
  createdAt: number;
  updatedAt: number;
}

export interface LegacyAskConversation {
  id: string;
  createdAt: number;
  updatedAt: number;
  turns: AskTurn[];
}

export interface LegacyAskState {
  activeId: string | null;
  conversations: LegacyAskConversation[];
}

/** Earlier questions sent with a follow-up so the model can resolve it. */
export interface AskHistoryTurn {
  question: string;
  answer: string;
}

export const ASK_HISTORY_STORAGE_KEY = "memos.ask.history";
export const LOCAL_CONVERSATION_PREFIX = "local:";
export const MAX_SAVED_CONVERSATIONS = 20;
export const MAX_HISTORY_TURNS = 4;

const ASK_CONVERSATION_NAME_PREFIX = "askConversations/";

export const askConversationName = (id: string): string => `${ASK_CONVERSATION_NAME_PREFIX}${id}`;

export const askConversationId = (name: string): string => name.split("/").filter(Boolean).pop() ?? "";

export const isLocalConversationId = (id: string): boolean => id.startsWith(LOCAL_CONVERSATION_PREFIX);

export const sortAskConversations = (conversations: AskConversation[]): AskConversation[] =>
  [...conversations].sort((a, b) => b.updatedAt - a.updatedAt);

const isRecord = (value: unknown): value is Record<string, unknown> => typeof value === "object" && value !== null && !Array.isArray(value);

const asString = (value: unknown): string => (typeof value === "string" ? value : "");

const asNumber = (value: unknown, fallback = 0): number => (typeof value === "number" && Number.isFinite(value) ? value : fallback);

const asStringArray = (value: unknown): string[] =>
  Array.isArray(value) ? value.filter((item): item is string => typeof item === "string") : [];

const asNumberArray = (value: unknown): number[] =>
  Array.isArray(value) ? value.filter((item): item is number => typeof item === "number" && Number.isFinite(item)) : [];

const emptyLegacyState = (): LegacyAskState => ({ activeId: null, conversations: [] });

const timestampToMillis = (timestamp: { seconds: bigint | number; nanos: number } | undefined): number => {
  if (!timestamp) return 0;
  const millis = Number(timestamp.seconds) * 1000 + Math.floor(Number(timestamp.nanos) / 1_000_000);
  return Number.isFinite(millis) && millis > 0 ? millis : 0;
};

const parseEvidence = (value: unknown): AskEvidence | undefined => {
  if (!isRecord(value) || typeof value.number !== "number" || !Number.isFinite(value.number)) return undefined;
  if (typeof value.memo !== "string" || typeof value.snippet !== "string") return undefined;
  const date = typeof value.createTime === "string" ? new Date(value.createTime) : undefined;
  const createTime = date && !Number.isNaN(date.getTime()) ? timestampFromDate(date) : undefined;
  return create(AskEvidenceSchema, {
    number: value.number,
    memo: value.memo,
    snippet: value.snippet,
    ...(createTime ? { createTime } : {}),
    tags: asStringArray(value.tags),
    sources: asStringArray(value.sources),
    vectorRank: asNumber(value.vectorRank),
    keywordRank: asNumber(value.keywordRank),
    score: asNumber(value.score),
  });
};

const parseConclusion = (value: unknown): AskConclusion | undefined => {
  if (!isRecord(value)) return undefined;
  return create(AskConclusionSchema, {
    status: asNumber(value.status),
    citedNumbers: asNumberArray(value.citedNumbers),
  });
};

const parseTurn = (value: unknown): AskTurn | undefined => {
  if (!isRecord(value)) return undefined;
  const id = asNumber(value.id);
  const question = asString(value.question).trim();
  if (id <= 0 || !question) return undefined;
  const evidence = Array.isArray(value.evidence)
    ? value.evidence.map(parseEvidence).filter((item): item is AskEvidence => item !== undefined)
    : [];
  const conclusion = parseConclusion(value.conclusion);
  const error = asString(value.error);
  return {
    id,
    question,
    evidence,
    answer: asString(value.answer),
    ...(conclusion ? { conclusion } : {}),
    pending: false,
    stopped: value.stopped === true,
    ...(error ? { error } : {}),
  };
};

const parseLegacyConversation = (value: unknown): LegacyAskConversation | undefined => {
  if (!isRecord(value)) return undefined;
  const id = asString(value.id);
  if (!id) return undefined;
  const turns = Array.isArray(value.turns) ? value.turns.map(parseTurn).filter((turn): turn is AskTurn => turn !== undefined) : [];
  if (turns.length === 0) return undefined;
  const createdAt = asNumber(value.createdAt, Date.now());
  const updatedAt = asNumber(value.updatedAt, createdAt);
  return { id, createdAt, updatedAt, turns };
};

/** Reads the conversations the browser kept before history moved to the server. */
export const loadLegacyAskState = (): LegacyAskState => {
  if (typeof window === "undefined") return emptyLegacyState();
  try {
    const raw = window.localStorage.getItem(ASK_HISTORY_STORAGE_KEY);
    if (!raw) return emptyLegacyState();
    const value: unknown = JSON.parse(raw);
    if (!isRecord(value)) return emptyLegacyState();
    const conversations = (Array.isArray(value.conversations) ? value.conversations : [])
      .map(parseLegacyConversation)
      .filter((item): item is LegacyAskConversation => item !== undefined)
      .sort((a, b) => b.updatedAt - a.updatedAt)
      .slice(0, MAX_SAVED_CONVERSATIONS);
    let activeId: string | null = null;
    if (typeof value.activeId === "string") {
      activeId = conversations.some((item) => item.id === value.activeId) ? value.activeId : (conversations[0]?.id ?? null);
    }
    return { activeId, conversations };
  } catch {
    return emptyLegacyState();
  }
};

/** Removes the browser copy once its conversations have been uploaded. */
export const clearLegacyAskState = (): void => {
  if (typeof window === "undefined") return;
  try {
    window.localStorage.removeItem(ASK_HISTORY_STORAGE_KEY);
  } catch {
    // Nothing to clear when browser storage is unavailable.
  }
};

const askTurnFromProto = (turn: AskConversationTurn, id: number): AskTurn => ({
  id,
  question: turn.question,
  evidence: [...turn.evidence],
  answer: turn.answer,
  ...(turn.conclusion ? { conclusion: turn.conclusion } : {}),
  pending: false,
  stopped: turn.stopped,
  ...(turn.error ? { error: turn.error } : {}),
});

/** Builds the local conversation from the server resource. */
export const askConversationFromProto = (conversation: AskConversationProto): AskConversation => ({
  id: askConversationId(conversation.name),
  topic: conversation.topic,
  project: conversation.project,
  createdAt: timestampToMillis(conversation.createTime),
  updatedAt: timestampToMillis(conversation.updateTime),
  turns: conversation.turns.map((turn, index) => askTurnFromProto(turn, index + 1)),
});

/** Builds the request turn stored by the server. A pending turn is saved as stopped. */
export const askTurnToProto = (turn: AskTurn): AskConversationTurn =>
  create(AskConversationTurnSchema, {
    question: turn.question,
    answer: turn.answer,
    evidence: turn.evidence,
    ...(turn.conclusion ? { conclusion: turn.conclusion } : {}),
    stopped: turn.stopped || turn.pending,
    ...(turn.error ? { error: turn.error } : {}),
  });

/** Builds the local project from the server resource. */
export const askProjectFromProto = (project: AskProjectProto): AskProject => ({
  name: project.name,
  title: project.title,
  memory: project.memory,
  createdAt: timestampToMillis(project.createTime),
  updatedAt: timestampToMillis(project.updateTime),
});

/** The recent completed exchanges of a conversation, oldest first. */
export const historyFromTurns = (turns: AskTurn[]): AskHistoryTurn[] =>
  turns
    .filter((turn) => !turn.pending && !turn.stopped && !turn.error && turn.question.trim() !== "" && turn.answer.trim() !== "")
    .slice(-MAX_HISTORY_TURNS)
    .map((turn) => ({ question: turn.question.trim(), answer: turn.answer.trim() }));
