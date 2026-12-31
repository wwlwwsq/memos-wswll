import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import { createContext, type ReactNode, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import { useLocation } from "react-router-dom";
import { getSidebarRouteKind } from "@/components/AppSidebar/routes";
import { askServiceClient } from "@/connect";
import useCurrentUser from "@/hooks/useCurrentUser";
import {
  type AskConversation,
  type AskProject,
  type AskTurn,
  askConversationFromProto,
  askConversationName,
  askProjectFromProto,
  askTurnToProto,
  clearLegacyAskState,
  historyFromTurns,
  isLocalConversationId,
  loadLegacyAskState,
  sortAskConversations,
} from "@/lib/ask-history";
import { getErrorMessage } from "@/lib/error";
import { showErrorToast } from "@/lib/toast";
import { AskConversationSchema, AskProjectSchema } from "@/types/proto/api/ask_service_pb";

export interface AskMemosContextValue {
  /** True while the caller's saved conversations and projects load. */
  loading: boolean;
  conversations: AskConversation[];
  projects: AskProject[];
  activeId: string | null;
  /** The active conversation's turns. */
  turns: AskTurn[];
  /** True while an answer streams or its turn is being saved. */
  pending: boolean;
  /** Resource names of projects whose shared memory is being distilled. */
  refreshingProjects: string[];
  ask: (input: string) => Promise<void>;
  stop: () => void;
  newConversation: () => void;
  selectConversation: (conversationId: string) => void;
  deleteConversation: (conversationId: string) => Promise<void>;
  updateConversation: (conversationId: string, changes: { topic?: string; project?: string }) => Promise<void>;
  createProject: (input: { title: string; memory: string }) => Promise<AskProject>;
  updateProject: (name: string, changes: { title?: string; memory?: string }) => Promise<AskProject>;
  deleteProject: (name: string) => Promise<void>;
  refreshProjectMemory: (name: string) => Promise<void>;
}

const EMPTY_TURNS: AskTurn[] = [];

const AskMemosContext = createContext<AskMemosContextValue | null>(null);

const createLocalConversationId = () => {
  if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") {
    return `local:${crypto.randomUUID()}`;
  }
  return `local:${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
};

/**
 * Owns the caller's Ask conversations and projects so the sidebar and the Ask
 * page share one copy. Conversations are saved on the server; conversations
 * from the browser's old local history are uploaded once when the server has
 * none.
 */
export const AskMemosProvider = ({ children }: { children: ReactNode }) => {
  const currentUser = useCurrentUser();
  const userName = currentUser?.name ?? null;
  const location = useLocation();
  const askRouteActive = getSidebarRouteKind(location.pathname) === "ask";

  const [loading, setLoading] = useState(false);
  const [loadedForUser, setLoadedForUser] = useState<string | null>(null);
  const [conversations, setConversations] = useState<AskConversation[]>([]);
  const [projects, setProjects] = useState<AskProject[]>([]);
  const [activeId, setActiveId] = useState<string | null>(null);
  const [syncing, setSyncing] = useState(false);
  const [refreshingProjects, setRefreshingProjects] = useState<string[]>([]);

  const conversationsRef = useRef(conversations);
  conversationsRef.current = conversations;
  const projectsRef = useRef(projects);
  projectsRef.current = projects;
  const activeIdRef = useRef(activeId);
  activeIdRef.current = activeId;
  const requestRef = useRef<AbortController | undefined>(undefined);
  const refreshChainsRef = useRef(new Map<string, Promise<void>>());
  const projectRevisionRef = useRef<Record<string, number>>({});

  useEffect(() => {
    if (!userName) {
      setConversations([]);
      setProjects([]);
      setActiveId(null);
      setLoadedForUser(null);
      setLoading(false);
      return;
    }
    if (!askRouteActive || loadedForUser === userName) return;
    let cancelled = false;
    setLoading(true);
    void (async () => {
      try {
        const [conversationResponse, projectResponse] = await Promise.all([
          askServiceClient.listAskConversations({}),
          askServiceClient.listAskProjects({}),
        ]);
        if (cancelled) return;
        let loadedConversations = conversationResponse.askConversations.map(askConversationFromProto).filter((item) => item.id !== "");
        const loadedProjects = projectResponse.askProjects.map(askProjectFromProto);

        let migratedActiveId: string | null = null;
        if (loadedConversations.length === 0) {
          const legacy = loadLegacyAskState();
          if (legacy.conversations.length > 0) {
            const migrated: AskConversation[] = [];
            for (const conversation of legacy.conversations) {
              try {
                const response = await askServiceClient.createAskConversation({
                  askConversation: create(AskConversationSchema, {
                    topic: "",
                    project: "",
                    turns: conversation.turns.map(askTurnToProto),
                  }),
                });
                const mapped = askConversationFromProto(response);
                migrated.push(mapped);
                if (legacy.activeId === conversation.id) {
                  migratedActiveId = mapped.id;
                }
              } catch {
                // Leave the legacy copy for a later attempt when an upload fails.
              }
            }
            if (migrated.length > 0) {
              loadedConversations = sortAskConversations(migrated);
            }
            if (migrated.length === legacy.conversations.length) {
              clearLegacyAskState();
            }
          }
        }
        if (cancelled) return;
        setConversations(loadedConversations);
        setProjects(loadedProjects);
        const newestId = sortAskConversations(loadedConversations)[0]?.id ?? null;
        setActiveId((previous) =>
          previous && loadedConversations.some((item) => item.id === previous) ? previous : (migratedActiveId ?? newestId),
        );
        setLoadedForUser(userName);
      } catch {
        // Keep the previous state; entering the Ask route again retries the load.
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [userName, askRouteActive, loadedForUser]);

  const refreshProjectMemory = useCallback(async (name: string) => {
    if (!name) return;
    const run = async () => {
      const revision = projectRevisionRef.current[name] ?? 0;
      setRefreshingProjects((previous) => (previous.includes(name) ? previous : [...previous, name]));
      try {
        const response = await askServiceClient.refreshAskProjectMemory({ name });
        if ((projectRevisionRef.current[name] ?? 0) !== revision) return;
        if (!projectsRef.current.some((project) => project.name === name)) return;
        const project = askProjectFromProto(response);
        setProjects((previous) => previous.map((item) => (item.name === name ? project : item)));
      } catch {
        // Keep the project's current memory when distillation fails; a later turn retries.
      } finally {
        setRefreshingProjects((previous) => previous.filter((item) => item !== name));
      }
    };
    const previous = refreshChainsRef.current.get(name);
    const next = (previous ? previous.catch(() => {}) : Promise.resolve()).then(run);
    refreshChainsRef.current.set(name, next);
    try {
      await next;
    } finally {
      if (refreshChainsRef.current.get(name) === next) {
        refreshChainsRef.current.delete(name);
      }
    }
  }, []);

  const ask = useCallback(
    async (input: string) => {
      const query = input.trim();
      if (!query || requestRef.current) return;
      const controller = new AbortController();
      requestRef.current = controller;

      const active = conversationsRef.current.find((conversation) => conversation.id === activeIdRef.current);
      const history = historyFromTurns(active?.turns ?? []);
      const conversationId = active?.id ?? createLocalConversationId();
      const now = Date.now();
      const turnId = (active?.turns[active.turns.length - 1]?.id ?? 0) + 1;
      let finalTurn: AskTurn = { id: turnId, question: query, evidence: [], answer: "", pending: true, stopped: false };

      if (active) {
        setConversations((previous) =>
          previous.map((conversation) =>
            conversation.id === conversationId
              ? { ...conversation, updatedAt: now, turns: [...conversation.turns, finalTurn] }
              : conversation,
          ),
        );
      } else {
        const created: AskConversation = { id: conversationId, topic: "", project: "", createdAt: now, updatedAt: now, turns: [finalTurn] };
        setConversations((previous) => [created, ...previous]);
        setActiveId(conversationId);
      }

      const applyTurn = (changes: (turn: AskTurn) => AskTurn) => {
        finalTurn = changes(finalTurn);
        const snapshot = finalTurn;
        setConversations((previous) =>
          previous.map((conversation) =>
            conversation.id === conversationId
              ? { ...conversation, updatedAt: Date.now(), turns: conversation.turns.map((turn) => (turn.id === turnId ? snapshot : turn)) }
              : conversation,
          ),
        );
      };

      try {
        const request = { query, history, ...(active?.project ? { project: active.project } : {}) };
        const stream = askServiceClient.askMemos(request, { signal: controller.signal });
        for await (const response of stream) {
          const event = response.event;
          if (event.case === "evidence") {
            applyTurn((turn) => ({ ...turn, evidence: event.value.items }));
          } else if (event.case === "textDelta") {
            const delta = event.value;
            applyTurn((turn) => ({ ...turn, answer: turn.answer + delta }));
          } else if (event.case === "conclusion") {
            const conclusion = event.value;
            applyTurn((turn) => ({ ...turn, conclusion }));
          }
        }
      } catch (error) {
        if (controller.signal.aborted) {
          applyTurn((turn) => ({ ...turn, stopped: true }));
        } else {
          const message = getErrorMessage(error);
          applyTurn((turn) => ({ ...turn, error: message }));
        }
      }
      applyTurn((turn) => ({ ...turn, pending: false }));

      setSyncing(true);
      let savedConversation: AskConversation | undefined;
      try {
        const completedTurns = [...(active?.turns ?? []), finalTurn];
        if (active && !isLocalConversationId(active.id)) {
          const response = await askServiceClient.appendAskConversationTurn({
            parent: askConversationName(active.id),
            turn: askTurnToProto(finalTurn),
          });
          savedConversation = askConversationFromProto(response);
        } else {
          const response = await askServiceClient.createAskConversation({
            askConversation: create(AskConversationSchema, {
              topic: active?.topic ?? "",
              project: active?.project ?? "",
              turns: completedTurns.map(askTurnToProto),
            }),
          });
          savedConversation = askConversationFromProto(response);
        }
      } catch (error) {
        showErrorToast(getErrorMessage(error));
      } finally {
        setSyncing(false);
        if (requestRef.current === controller) requestRef.current = undefined;
      }

      if (!savedConversation) return;
      const saved = savedConversation;
      setConversations((previous) =>
        previous
          .map((conversation) => (conversation.id === conversationId ? saved : conversation))
          .filter((conversation, index, items) => items.findIndex((item) => item.id === conversation.id) === index),
      );
      if (conversationId !== saved.id) {
        setActiveId((previous) => (previous === conversationId ? saved.id : previous));
      }
      if (saved.project) {
        void refreshProjectMemory(saved.project);
      }
    },
    [refreshProjectMemory],
  );

  const stop = useCallback(() => {
    requestRef.current?.abort();
  }, []);

  const newConversation = useCallback(() => {
    if (requestRef.current) return;
    setActiveId((previous) => (previous === null ? previous : null));
  }, []);

  const selectConversation = useCallback((conversationId: string) => {
    if (requestRef.current) return;
    if (!conversationsRef.current.some((conversation) => conversation.id === conversationId)) return;
    setActiveId(conversationId);
  }, []);

  const deleteConversation = useCallback(async (conversationId: string) => {
    if (requestRef.current) return;
    const target = conversationsRef.current.find((conversation) => conversation.id === conversationId);
    if (!target) return;
    if (!isLocalConversationId(target.id)) {
      await askServiceClient.deleteAskConversation({ name: askConversationName(target.id) });
    }
    const remaining = conversationsRef.current.filter((conversation) => conversation.id !== conversationId);
    setConversations(remaining);
    if (activeIdRef.current === conversationId) {
      setActiveId(sortAskConversations(remaining)[0]?.id ?? null);
    }
  }, []);

  const updateConversation = useCallback(
    async (conversationId: string, changes: { topic?: string; project?: string }) => {
      const current = conversationsRef.current.find((conversation) => conversation.id === conversationId);
      if (!current) throw new Error("conversation not found");
      if (isLocalConversationId(current.id)) {
        setConversations((previous) =>
          previous.map((conversation) => (conversation.id === conversationId ? { ...conversation, ...changes } : conversation)),
        );
        return;
      }
      const paths: string[] = [];
      const askConversation = create(AskConversationSchema, {
        name: askConversationName(current.id),
        topic: current.topic,
        project: current.project,
      });
      if (changes.topic !== undefined) {
        askConversation.topic = changes.topic.trim();
        paths.push("topic");
      }
      if (changes.project !== undefined) {
        askConversation.project = changes.project;
        paths.push("project");
      }
      if (paths.length === 0) return;
      const response = await askServiceClient.updateAskConversation({
        askConversation,
        updateMask: create(FieldMaskSchema, { paths }),
      });
      const updated = askConversationFromProto(response);
      setConversations((previous) => previous.map((conversation) => (conversation.id === conversationId ? updated : conversation)));
      if (changes.project !== undefined && updated.project && updated.project !== current.project) {
        const hasAnswer = updated.turns.some((turn) => !turn.pending && !turn.stopped && !turn.error && turn.answer.trim() !== "");
        if (hasAnswer) {
          void refreshProjectMemory(updated.project);
        }
      }
    },
    [refreshProjectMemory],
  );

  const createProject = useCallback(async (input: { title: string; memory: string }) => {
    const response = await askServiceClient.createAskProject({
      askProject: create(AskProjectSchema, { title: input.title.trim(), memory: input.memory.trim() }),
    });
    const created = askProjectFromProto(response);
    setProjects((previous) => [created, ...previous]);
    return created;
  }, []);

  const updateProject = useCallback(async (name: string, changes: { title?: string; memory?: string }) => {
    const current = projectsRef.current.find((project) => project.name === name);
    if (!current) throw new Error("project not found");
    const paths: string[] = [];
    const askProject = create(AskProjectSchema, { name, title: current.title, memory: current.memory });
    if (changes.title !== undefined) {
      askProject.title = changes.title.trim();
      paths.push("title");
    }
    if (changes.memory !== undefined) {
      // A manual edit lands after any distillation in flight, so it is not overwritten.
      projectRevisionRef.current[name] = (projectRevisionRef.current[name] ?? 0) + 1;
      const pendingRefresh = refreshChainsRef.current.get(name);
      if (pendingRefresh) {
        await pendingRefresh.catch(() => {});
      }
      askProject.memory = changes.memory.trim();
      paths.push("memory");
    }
    if (paths.length === 0) return current;
    const response = await askServiceClient.updateAskProject({
      askProject,
      updateMask: create(FieldMaskSchema, { paths }),
    });
    const updated = askProjectFromProto(response);
    setProjects((previous) =>
      previous.some((project) => project.name === name)
        ? previous.map((project) => (project.name === name ? updated : project))
        : [...previous, updated],
    );
    return updated;
  }, []);

  const deleteProject = useCallback(async (name: string) => {
    await askServiceClient.deleteAskProject({ name });
    setProjects((previous) => previous.filter((project) => project.name !== name));
    setConversations((previous) =>
      previous.map((conversation) => (conversation.project === name ? { ...conversation, project: "" } : conversation)),
    );
  }, []);

  const activeConversation = conversations.find((conversation) => conversation.id === activeId);
  const turns = activeConversation?.turns ?? EMPTY_TURNS;
  const pending = turns.some((turn) => turn.pending) || syncing;

  const value = useMemo<AskMemosContextValue>(
    () => ({
      loading,
      conversations,
      projects,
      activeId,
      turns,
      pending,
      refreshingProjects,
      ask,
      stop,
      newConversation,
      selectConversation,
      deleteConversation,
      updateConversation,
      createProject,
      updateProject,
      deleteProject,
      refreshProjectMemory,
    }),
    [
      loading,
      conversations,
      projects,
      activeId,
      turns,
      pending,
      refreshingProjects,
      ask,
      stop,
      newConversation,
      selectConversation,
      deleteConversation,
      updateConversation,
      createProject,
      updateProject,
      deleteProject,
      refreshProjectMemory,
    ],
  );

  return <AskMemosContext.Provider value={value}>{children}</AskMemosContext.Provider>;
};

/** Reads the shared Ask conversations and projects. */
export const useAskMemos = (): AskMemosContextValue => {
  const value = useContext(AskMemosContext);
  if (!value) {
    throw new Error("useAskMemos must be used within AskMemosProvider");
  }
  return value;
};
