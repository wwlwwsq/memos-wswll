import { useCallback, useEffect, useRef, useState } from "react";
import { askServiceClient } from "@/connect";
import { getErrorMessage } from "@/lib/error";
import type { AskConclusion, AskEvidence } from "@/types/proto/api/ask_service_pb";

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

/** Asks a question from memos, keeping each turn as its answer streams in. */
export const useAskMemos = () => {
  const [turns, setTurns] = useState<AskTurn[]>([]);
  const [pending, setPending] = useState(false);
  const nextId = useRef(1);
  const request = useRef<AbortController | undefined>(undefined);

  // Leaving the page cancels the answer still being written.
  useEffect(() => () => request.current?.abort(), []);

  const ask = useCallback(async (input: string) => {
    const query = input.trim();
    if (!query || request.current) return;
    const controller = new AbortController();
    request.current = controller;
    const id = nextId.current++;
    setPending(true);
    setTurns((previous) => [...previous, { id, question: query, evidence: [], answer: "", pending: true, stopped: false }]);
    const update = (changes: (turn: AskTurn) => AskTurn) => {
      setTurns((previous) => previous.map((turn) => (turn.id === id ? changes(turn) : turn)));
    };

    try {
      const stream = askServiceClient.askMemos({ query }, { signal: controller.signal });
      for await (const response of stream) {
        const event = response.event;
        if (event.case === "evidence") {
          const items = event.value.items;
          update((turn) => ({ ...turn, evidence: items }));
        } else if (event.case === "textDelta") {
          const delta = event.value;
          update((turn) => ({ ...turn, answer: turn.answer + delta }));
        } else if (event.case === "conclusion") {
          const conclusion = event.value;
          update((turn) => ({ ...turn, conclusion }));
        }
      }
    } catch (error) {
      if (controller.signal.aborted) {
        update((turn) => ({ ...turn, stopped: true }));
      } else {
        const message = getErrorMessage(error);
        update((turn) => ({ ...turn, error: message }));
      }
    } finally {
      update((turn) => ({ ...turn, pending: false }));
      if (request.current === controller) {
        request.current = undefined;
        setPending(false);
      }
    }
  }, []);

  const stop = useCallback(() => {
    request.current?.abort();
  }, []);

  return { turns, pending, ask, stop };
};
