import { ConnectError } from "@connectrpc/connect";
import { Button, Dialog, Spinner, Tooltip } from "@usememos/ui";
import { CircleAlertIcon, MicIcon, PhoneOffIcon, SquareIcon, Volume2Icon, VolumeXIcon } from "lucide-react";
import { type CSSProperties, useCallback, useEffect, useRef, useState } from "react";
import { VoiceWaveform } from "@/components/MemoEditor/edit/components/VoiceWaveform";
import { useAudioRecorder } from "@/components/MemoEditor/edit/hooks/useAudioRecorder";
import { useAudioWaveform } from "@/components/MemoEditor/edit/hooks/useAudioWaveform";
import { transcriptionService } from "@/components/MemoEditor/edit/services/transcriptionService";
import { formatAudioTime } from "@/components/MemoMetadata/Attachment/attachmentHelpers";
import type { AskTurn } from "@/hooks/useAskMemos";
import { useSpeechSynthesis } from "@/hooks/useSpeechSynthesis";
import { speakableAnswer } from "@/lib/ask-answer";
import { cn } from "@/lib/utils";
import { AskStatus } from "@/types/proto/api/ask_service_pb";
import { useTranslate } from "@/utils/i18n";

export interface AskVoiceCallProps {
  turns: AskTurn[];
  pending: boolean;
  onAsk: (question: string) => Promise<void>;
  onClose: () => void;
}

type CallPhase = "ready" | "permission" | "recording" | "transcribing" | "asking" | "speaking" | "error";

/**
 * A call-style voice session over Ask. Speech becomes a question through the
 * instance transcription provider, the streamed answer stays visible, and the
 * browser reads the grounded reply back when speech synthesis is available.
 */
const AskVoiceCall = ({ turns, pending, onAsk, onClose }: AskVoiceCallProps) => {
  const t = useTranslate();
  const [transcribing, setTranscribing] = useState(false);
  const [error, setError] = useState<string>();
  const [lastQuestion, setLastQuestion] = useState("");
  const [activeTurnId, setActiveTurnId] = useState<number | null>(null);
  const [speakerEnabled, setSpeakerEnabled] = useState(true);
  const [callSeconds, setCallSeconds] = useState(0);
  const turnsRef = useRef(turns);
  turnsRef.current = turns;
  const speakerEnabledRef = useRef(speakerEnabled);
  speakerEnabledRef.current = speakerEnabled;
  const transcribeController = useRef<AbortController | undefined>(undefined);
  const expectedTurnId = useRef<number | null>(null);
  const { supported: speechSupported, speaking, speak, cancel: cancelSpeech } = useSpeechSynthesis();

  const transcribeRecording = useCallback(
    async (file: File) => {
      transcribeController.current?.abort();
      const controller = new AbortController();
      transcribeController.current = controller;
      setError(undefined);
      setTranscribing(true);
      try {
        const text = (await transcriptionService.transcribeFile(file, controller.signal)).trim();
        if (controller.signal.aborted) return;
        if (!text) {
          setError(t("ask.voice-no-speech"));
          return;
        }
        const nextId = (turnsRef.current[turnsRef.current.length - 1]?.id ?? 0) + 1;
        expectedTurnId.current = nextId;
        setActiveTurnId(nextId);
        setLastQuestion(text);
        void Promise.resolve(onAsk(text)).catch(() => {});
      } catch (caught) {
        if (controller.signal.aborted) return;
        setError(caught instanceof ConnectError && caught.rawMessage ? caught.rawMessage : t("ask.voice-transcribe-error"));
      } finally {
        if (transcribeController.current === controller) transcribeController.current = undefined;
        if (!controller.signal.aborted) setTranscribing(false);
      }
    },
    [onAsk, t],
  );

  const recorder = useAudioRecorder({
    onRecordingComplete: (localFile) => {
      void transcribeRecording(localFile.file);
    },
    onRecordingEmpty: () => {
      setTranscribing(false);
      setError(t("ask.voice-no-speech"));
    },
  });

  const recorderError =
    recorder.status === "error" || recorder.status === "unsupported"
      ? (recorder.error ?? (recorder.status === "unsupported" ? t("editor.recording-unsupported") : t("editor.recording-failed")))
      : undefined;
  const displayError = error ?? recorderError;
  const phase: CallPhase = displayError
    ? "error"
    : recorder.status === "requesting_permission"
      ? "permission"
      : transcribing
        ? "transcribing"
        : recorder.status === "recording"
          ? "recording"
          : pending
            ? "asking"
            : speaking
              ? "speaking"
              : "ready";

  const waveformLevels = useAudioWaveform(recorder.recordingStream, phase === "recording");

  useEffect(() => {
    const timer = window.setInterval(() => setCallSeconds((seconds) => seconds + 1), 1000);
    return () => window.clearInterval(timer);
  }, []);

  useEffect(
    () => () => {
      transcribeController.current?.abort();
    },
    [],
  );

  useEffect(() => {
    const turnId = expectedTurnId.current;
    if (turnId === null || pending) return;
    const turn = turns.find((item) => item.id === turnId);
    if (!turn || turn.pending) return;
    expectedTurnId.current = null;
    if (turn.error) {
      setError(turn.error);
      return;
    }
    if (turn.stopped) {
      setError(t("ask.stopped"));
      return;
    }
    const status = turn.conclusion?.status;
    let speech = "";
    if (status === AskStatus.ANSWERED) {
      speech = speakableAnswer(turn.answer);
    } else if (status === AskStatus.NO_RELEVANT_MEMOS) {
      speech = t("ask.status-no-relevant-memos");
    } else if (status === AskStatus.UNCITED_ANSWER) {
      speech = t("ask.status-uncited-answer");
    } else if (turn.answer) {
      speech = speakableAnswer(turn.answer);
    }
    if (speech && speakerEnabledRef.current && speechSupported) {
      speak(speech);
    }
  }, [pending, speak, speechSupported, t, turns]);

  const activeTurn = activeTurnId === null ? undefined : turns.find((turn) => turn.id === activeTurnId);
  const question = activeTurn?.question || lastQuestion;
  const answer = activeTurn?.answer ?? "";
  const outcome =
    activeTurn?.conclusion?.status === AskStatus.NO_RELEVANT_MEMOS
      ? t("ask.status-no-relevant-memos")
      : activeTurn?.conclusion?.status === AskStatus.UNCITED_ANSWER
        ? t("ask.status-uncited-answer")
        : activeTurn?.stopped
          ? t("ask.stopped")
          : "";

  const handleStopRecording = () => {
    if (phase !== "recording") return;
    setError(undefined);
    setTranscribing(true);
    if (!recorder.stopRecording("transcribe")) setTranscribing(false);
  };

  const handleMainAction = () => {
    if (recorder.status === "unsupported") return;
    if (phase === "recording") {
      handleStopRecording();
      return;
    }
    if (phase === "speaking") {
      cancelSpeech();
      setError(undefined);
      void recorder.startRecording();
      return;
    }
    if (phase === "ready" || phase === "error") {
      if (recorder.status === "error") recorder.resetRecording();
      setError(undefined);
      void recorder.startRecording();
    }
  };

  const handleClose = () => {
    transcribeController.current?.abort();
    cancelSpeech();
    recorder.resetRecording();
    onClose();
  };

  const toggleSpeaker = () => {
    if (speakerEnabled) cancelSpeech();
    setSpeakerEnabled((enabled) => !enabled);
  };

  let statusText = t("ask.voice-tap-to-talk");
  if (phase === "error") {
    statusText = displayError ?? t("ask.voice-transcribe-error");
  } else if (phase === "permission") {
    statusText = t("ask.voice-requesting-permission");
  } else if (phase === "recording") {
    statusText = t("ask.voice-listening");
  } else if (phase === "transcribing") {
    statusText = t("ask.voice-transcribing");
  } else if (phase === "asking") {
    statusText = t("ask.thinking");
  } else if (phase === "speaking") {
    statusText = t("ask.voice-speaking");
  }

  let mainLabel = t("ask.voice-tap-to-talk");
  let mainIcon = <MicIcon />;
  let mainLoading = false;
  if (phase === "permission") {
    mainLabel = t("ask.voice-requesting-permission");
    mainLoading = true;
  } else if (phase === "recording") {
    mainLabel = t("ask.voice-stop-recording");
    mainIcon = <SquareIcon />;
  } else if (phase === "transcribing") {
    mainLabel = t("ask.voice-transcribing");
    mainLoading = true;
  } else if (phase === "asking") {
    mainLabel = t("ask.thinking");
    mainLoading = true;
  } else if (phase === "speaking") {
    mainLabel = t("ask.voice-interrupt");
  }

  const muteLabel = speakerEnabled ? t("ask.voice-mute") : t("ask.voice-unmute");
  const muteTooltip = speechSupported ? muteLabel : t("ask.voice-speech-unsupported");
  const active = phase === "recording" || phase === "speaking";

  let orbIcon: React.ReactNode = <MicIcon className="mu-icon" aria-hidden />;
  if (phase === "transcribing" || phase === "asking") {
    orbIcon = <Spinner size="sm" aria-hidden />;
  } else if (phase === "speaking") {
    orbIcon = <Volume2Icon className="mu-icon" aria-hidden />;
  } else if (phase === "error") {
    orbIcon = <CircleAlertIcon className="mu-icon" aria-hidden />;
  }

  return (
    <Dialog.Root
      open
      onOpenChange={(open) => {
        if (!open) handleClose();
      }}
    >
      <Dialog.Popup closeLabel={t("common.close")} style={{ "--mu-dialog-width": "30rem" } as CSSProperties}>
        <div className="flex flex-col gap-5">
          <div className="flex items-start justify-between gap-4">
            <div className="min-w-0">
              <Dialog.Title>{t("ask.voice-call-title")}</Dialog.Title>
            </div>
            <span className="mt-0.5 shrink-0 font-mono mu-caption tabular-nums text-mu-text-secondary">{formatAudioTime(callSeconds)}</span>
          </div>

          <div className="flex flex-col items-center gap-3 rounded-mu-xl border border-mu-line bg-mu-well/30 px-5 py-7">
            <div className="relative flex size-28 items-center justify-center" aria-hidden>
              {active && (
                <>
                  <span className="absolute inset-0 rounded-full border border-mu-line motion-safe:animate-ping motion-reduce:hidden" />
                  <span className="absolute inset-3 rounded-full border border-mu-line/70 motion-safe:animate-pulse" />
                </>
              )}
              <span
                className={cn(
                  "relative flex size-16 items-center justify-center rounded-full border border-mu-line bg-mu-surface",
                  phase === "error" ? "text-mu-danger" : active ? "text-mu-primary" : "text-mu-text-secondary",
                )}
              >
                {orbIcon}
              </span>
            </div>

            <p role="status" aria-live="polite" className={cn("text-center mu-body", displayError ? "text-mu-danger" : "text-mu-text")}>
              {statusText}
            </p>
            {phase === "recording" && <VoiceWaveform levels={waveformLevels} className="max-w-[200px] overflow-hidden" />}

            {(question || answer || outcome) && (
              <div className="flex max-h-48 w-full flex-col gap-2 overflow-y-auto rounded-mu-lg border border-mu-line bg-mu-surface px-4 py-3">
                {question && <p className="break-words mu-label text-mu-text">{question}</p>}
                {answer && <p className="whitespace-pre-wrap break-words mu-body leading-relaxed text-mu-text">{answer}</p>}
                {outcome && <p className="mu-caption text-mu-text-secondary">{outcome}</p>}
              </div>
            )}
          </div>

          <div className="flex items-center justify-center gap-3">
            <Tooltip.Root>
              <Tooltip.Trigger
                render={
                  <Button
                    type="button"
                    variant="ghost"
                    disabled={!speechSupported}
                    focusableWhenDisabled
                    aria-label={muteLabel}
                    icon={speakerEnabled ? <Volume2Icon /> : <VolumeXIcon />}
                    onClick={toggleSpeaker}
                  />
                }
              />
              <Tooltip.Popup>{muteTooltip}</Tooltip.Popup>
            </Tooltip.Root>

            <Tooltip.Root>
              <Tooltip.Trigger
                render={
                  <Button
                    type="button"
                    variant={phase === "speaking" || phase === "error" ? "neutral" : "primary"}
                    shape="pill"
                    disabled={recorder.status === "unsupported"}
                    loading={mainLoading}
                    aria-label={mainLabel}
                    icon={mainIcon}
                    onClick={handleMainAction}
                    style={{ width: "3.5rem", height: "3.5rem" }}
                  />
                }
              />
              <Tooltip.Popup>{mainLabel}</Tooltip.Popup>
            </Tooltip.Root>

            <Button type="button" variant="neutral" icon={<PhoneOffIcon />} onClick={handleClose}>
              {t("ask.voice-end")}
            </Button>
          </div>
        </div>
      </Dialog.Popup>
    </Dialog.Root>
  );
};

export default AskVoiceCall;
