import { Code, ConnectError } from "@connectrpc/connect";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import AskVoiceCall from "@/components/AskVoiceCall";
import type { AskTurn } from "@/hooks/useAskMemos";
import { type AskConclusion, AskStatus } from "@/types/proto/api/ask_service_pb";

type RecorderStatus = "idle" | "requesting_permission" | "recording" | "error" | "unsupported";

interface RecorderOptions {
  onRecordingComplete: (localFile: { file: File }) => void;
  onRecordingEmpty?: () => void;
}

const state = vi.hoisted(() => ({
  options: undefined as RecorderOptions | undefined,
  setStatus: undefined as ((status: RecorderStatus) => void) | undefined,
  setRecorderError: undefined as ((error?: string) => void) | undefined,
  startCalls: 0,
  stopModes: [] as string[],
  resetCalls: 0,
  transcribeImpl: undefined as ((file: File, signal?: AbortSignal) => Promise<string>) | undefined,
  transcribeCalls: [] as { file: File; signal?: AbortSignal }[],
  speechSupported: true,
  spoken: [] as string[],
  cancelCalls: 0,
}));

vi.mock("@/utils/i18n", () => ({ useTranslate: () => (key: string) => key }));

vi.mock("@/components/MemoEditor/edit/hooks/useAudioRecorder", async () => {
  const React = await import("react");
  return {
    useAudioRecorder: (options: RecorderOptions) => {
      state.options = options;
      const [status, setStatus] = React.useState<RecorderStatus>("idle");
      const [error, setError] = React.useState<string | undefined>(undefined);
      React.useEffect(() => {
        state.setStatus = setStatus;
        state.setRecorderError = setError;
        return () => {
          state.setStatus = undefined;
          state.setRecorderError = undefined;
        };
      }, []);
      const startRecording = React.useCallback(async () => {
        state.startCalls += 1;
        setStatus("recording");
      }, []);
      const stopRecording = React.useCallback((mode = "attach") => {
        state.stopModes.push(mode);
        setStatus("idle");
        return true;
      }, []);
      const resetRecording = React.useCallback(() => {
        state.resetCalls += 1;
        setStatus("idle");
        setError(undefined);
      }, []);
      return {
        status,
        isBusy: status === "recording" || status === "requesting_permission",
        elapsedSeconds: 0,
        error,
        recordingStream: null,
        startRecording,
        stopRecording,
        resetRecording,
      };
    },
  };
});

vi.mock("@/components/MemoEditor/edit/hooks/useAudioWaveform", () => ({
  useAudioWaveform: () => [],
}));

vi.mock("@/components/MemoEditor/edit/services/transcriptionService", () => ({
  transcriptionService: {
    transcribeFile: (file: File, signal?: AbortSignal) => {
      state.transcribeCalls.push({ file, signal });
      return state.transcribeImpl?.(file, signal) ?? Promise.resolve("");
    },
  },
}));

vi.mock("@/hooks/useSpeechSynthesis", async () => {
  const React = await import("react");
  return {
    useSpeechSynthesis: () => {
      const [speaking, setSpeaking] = React.useState(false);
      const speak = React.useCallback((text: string) => {
        state.spoken.push(text);
        setSpeaking(true);
        return true;
      }, []);
      const cancel = React.useCallback(() => {
        state.cancelCalls += 1;
        setSpeaking(false);
      }, []);
      return { supported: state.speechSupported, speaking, speak, cancel };
    },
  };
});

const makeTurn = (overrides: Partial<AskTurn>): AskTurn => ({
  id: 1,
  question: "What did I write?",
  evidence: [],
  answer: "",
  pending: false,
  stopped: false,
  ...overrides,
});

const conclusion = (status: AskStatus) => ({ status, citedNumbers: [] }) as unknown as AskConclusion;

const renderCall = (initialTurns: AskTurn[] = []) => {
  const onAsk = vi.fn(async () => {});
  const onClose = vi.fn();
  const view = render(<AskVoiceCall turns={initialTurns} pending={false} onAsk={onAsk} onClose={onClose} />);
  const update = (turns: AskTurn[], pending = false) =>
    view.rerender(<AskVoiceCall turns={turns} pending={pending} onAsk={onAsk} onClose={onClose} />);
  return { view, onAsk, onClose, update };
};

const recordQuestion = async () => {
  fireEvent.click(screen.getByRole("button", { name: "ask.voice-tap-to-talk" }));
  fireEvent.click(screen.getByRole("button", { name: "ask.voice-stop-recording" }));
  await act(async () => {
    state.options?.onRecordingComplete({ file: new File(["voice"], "voice.webm", { type: "audio/webm" }) });
  });
};

describe("<AskVoiceCall>", () => {
  beforeEach(() => {
    state.options = undefined;
    state.setStatus = undefined;
    state.setRecorderError = undefined;
    state.startCalls = 0;
    state.stopModes = [];
    state.resetCalls = 0;
    state.transcribeImpl = undefined;
    state.transcribeCalls = [];
    state.speechSupported = true;
    state.spoken = [];
    state.cancelCalls = 0;
  });

  it("transcribes a recording, asks the question, and reads the cited answer", async () => {
    state.transcribeImpl = async () => "  What did I write?  ";
    const { view, onAsk, onClose, update } = renderCall();
    expect(screen.getByRole("status")).toHaveTextContent("ask.voice-tap-to-talk");

    fireEvent.click(screen.getByRole("button", { name: "ask.voice-tap-to-talk" }));
    expect(state.startCalls).toBe(1);
    expect(screen.getByRole("status")).toHaveTextContent("ask.voice-listening");

    fireEvent.click(screen.getByRole("button", { name: "ask.voice-stop-recording" }));
    expect(state.stopModes).toEqual(["transcribe"]);
    expect(screen.getByRole("status")).toHaveTextContent("ask.voice-transcribing");

    await act(async () => {
      state.options?.onRecordingComplete({ file: new File(["voice"], "voice.webm", { type: "audio/webm" }) });
    });
    await waitFor(() => expect(onAsk).toHaveBeenCalledExactlyOnceWith("What did I write?"));
    expect(screen.getByText("What did I write?")).toBeInTheDocument();

    update([makeTurn({ id: 1, pending: true })], true);
    expect(screen.getByRole("status")).toHaveTextContent("ask.thinking");

    update([
      makeTurn({
        id: 1,
        answer: "You wrote about Kyoto [1] and tea [2].",
        conclusion: conclusion(AskStatus.ANSWERED),
      }),
    ]);
    expect(state.spoken).toEqual(["You wrote about Kyoto and tea."]);
    expect(screen.getByRole("status")).toHaveTextContent("ask.voice-speaking");
    expect(screen.getByText("You wrote about Kyoto [1] and tea [2].")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "ask.voice-interrupt" }));
    expect(state.cancelCalls).toBe(1);
    expect(state.startCalls).toBe(2);
    expect(screen.getByRole("status")).toHaveTextContent("ask.voice-listening");

    fireEvent.click(screen.getByRole("button", { name: "ask.voice-end" }));
    expect(onClose).toHaveBeenCalledOnce();
    expect(state.resetCalls).toBeGreaterThanOrEqual(1);
    view.unmount();
  });

  it("speaks the outcome notice instead of an ungrounded answer", async () => {
    state.transcribeImpl = async () => "Do I like tea?";
    const { onAsk, update } = renderCall();
    await recordQuestion();
    await waitFor(() => expect(onAsk).toHaveBeenCalledWith("Do I like tea?"));

    update([
      makeTurn({
        id: 1,
        question: "Do I like tea?",
        answer: "Maybe [1].",
        conclusion: conclusion(AskStatus.NO_RELEVANT_MEMOS),
      }),
    ]);

    expect(state.spoken).toEqual(["ask.status-no-relevant-memos"]);
    expect(screen.getByText("ask.status-no-relevant-memos")).toBeInTheDocument();
  });

  it("does not read an uncited answer aloud", async () => {
    state.transcribeImpl = async () => "Tonight?";
    const { onAsk, update } = renderCall();
    await recordQuestion();
    await waitFor(() => expect(onAsk).toHaveBeenCalledWith("Tonight?"));

    update([
      makeTurn({
        id: 1,
        question: "Tonight?",
        answer: "A guess without sources.",
        conclusion: conclusion(AskStatus.UNCITED_ANSWER),
      }),
    ]);

    expect(state.spoken).toEqual(["ask.status-uncited-answer"]);
    expect(screen.getByText("A guess without sources.")).toBeInTheDocument();
  });

  it("stays silent when the speaker is muted", async () => {
    state.transcribeImpl = async () => "Quiet please";
    const { onAsk, update } = renderCall();
    fireEvent.click(screen.getByRole("button", { name: "ask.voice-mute" }));
    expect(screen.getByRole("button", { name: "ask.voice-unmute" })).toBeInTheDocument();

    await recordQuestion();
    await waitFor(() => expect(onAsk).toHaveBeenCalledWith("Quiet please"));
    update([makeTurn({ id: 1, answer: "Done [1].", conclusion: conclusion(AskStatus.ANSWERED) })]);

    expect(state.spoken).toEqual([]);
  });

  it("keeps a text answer when speech synthesis is unavailable", async () => {
    state.speechSupported = false;
    state.transcribeImpl = async () => "Read this";
    const { onAsk, update } = renderCall();
    expect(screen.getByRole("button", { name: "ask.voice-mute" })).toHaveAttribute("aria-disabled", "true");

    await recordQuestion();
    await waitFor(() => expect(onAsk).toHaveBeenCalledWith("Read this"));
    update([makeTurn({ id: 1, answer: "Answer [1].", conclusion: conclusion(AskStatus.ANSWERED) })]);

    expect(state.spoken).toEqual([]);
    expect(screen.getByText("Answer [1].")).toBeInTheDocument();
  });

  it("explains an empty transcription without asking", async () => {
    state.transcribeImpl = async () => "   ";
    const { onAsk } = renderCall();
    await recordQuestion();

    expect(screen.getByRole("status")).toHaveTextContent("ask.voice-no-speech");
    expect(onAsk).not.toHaveBeenCalled();
  });

  it("shows the transcription error and can start again", async () => {
    state.transcribeImpl = async () => {
      throw new ConnectError("provider declined", Code.Unavailable);
    };
    const { onAsk } = renderCall();
    await recordQuestion();
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("provider declined"));
    expect(onAsk).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "ask.voice-tap-to-talk" }));
    expect(state.startCalls).toBe(2);
  });

  it("falls back to a localized error for unexpected transcription failures", async () => {
    state.transcribeImpl = async () => {
      throw new Error("boom");
    };
    renderCall();
    await recordQuestion();

    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("ask.voice-transcribe-error"));
  });

  it("shows recorder errors such as a denied microphone", () => {
    renderCall();
    act(() => {
      state.setRecorderError?.("editor.microphone-denied");
      state.setStatus?.("error");
    });
    expect(screen.getByRole("status")).toHaveTextContent("editor.microphone-denied");
  });

  it("aborts an in-flight transcription when the call ends", async () => {
    let aborted = false;
    state.transcribeImpl = (_file, signal) =>
      new Promise<string>((_resolve, reject) => {
        signal?.addEventListener("abort", () => {
          aborted = true;
          reject(new DOMException("aborted", "AbortError"));
        });
      });
    const { onAsk, onClose } = renderCall();
    fireEvent.click(screen.getByRole("button", { name: "ask.voice-tap-to-talk" }));
    fireEvent.click(screen.getByRole("button", { name: "ask.voice-stop-recording" }));
    await act(async () => {
      state.options?.onRecordingComplete({ file: new File(["voice"], "voice.webm", { type: "audio/webm" }) });
    });
    expect(state.transcribeCalls).toHaveLength(1);

    fireEvent.click(screen.getByRole("button", { name: "ask.voice-end" }));
    expect(aborted).toBe(true);
    expect(onClose).toHaveBeenCalledOnce();
    expect(state.cancelCalls).toBe(1);
    expect(state.resetCalls).toBeGreaterThanOrEqual(1);
    await Promise.resolve();
    expect(onAsk).not.toHaveBeenCalled();
  });
});
