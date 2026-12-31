import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Badge, Button, Input, Spinner, Tooltip } from "@usememos/ui";
import { CircleAlertIcon, PhoneIcon, PlusIcon, SparklesIcon } from "lucide-react";
import { type FormEvent, useState } from "react";
import { Link } from "react-router-dom";
import AskVoiceCall from "@/components/AskVoiceCall";
import { useInstance } from "@/contexts/InstanceContext";
import { type AskTurn, useAskMemos } from "@/hooks/useAskMemos";
import useCurrentUser from "@/hooks/useCurrentUser";
import i18n from "@/i18n";
import { splitAnswerCitations } from "@/lib/ask-answer";
import { type AskEvidence, AskStatus } from "@/types/proto/api/ask_service_pb";
import { useTranslate } from "@/utils/i18n";

const EvidenceCard = ({ item, cited }: { item: AskEvidence; cited: boolean }) => {
  const t = useTranslate();
  return (
    <li>
      <Link
        to={`/${item.memo}`}
        className="flex flex-col gap-1.5 rounded-mu-lg border border-mu-line px-3 py-2.5 hover:bg-mu-hover focus-visible:border-mu-focus"
      >
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1 mu-caption text-mu-text-secondary">
          <span className="tabular-nums">[{item.number}]</span>
          {item.createTime && (
            <span className="tabular-nums">
              {timestampDate(item.createTime).toLocaleDateString(i18n.language, { year: "numeric", month: "short", day: "numeric" })}
            </span>
          )}
          {cited && (
            <Badge size="xs" tone="neutral">
              {t("ask.evidence-cited")}
            </Badge>
          )}
          {item.sources.includes("vector") && (
            <Badge size="xs" tone="outline">
              {t("ask.source-vector", { rank: item.vectorRank })}
            </Badge>
          )}
          {item.sources.includes("keyword") && (
            <Badge size="xs" tone="outline">
              {t("ask.source-keyword", { rank: item.keywordRank })}
            </Badge>
          )}
        </div>
        <p className="line-clamp-3 mu-body break-words text-mu-text">{item.snippet}</p>
        {item.tags.length > 0 && (
          <p className="mu-caption break-words text-mu-text-secondary">{item.tags.map((tag) => `#${tag}`).join(" ")}</p>
        )}
      </Link>
    </li>
  );
};

const AnswerText = ({ turn }: { turn: AskTurn }) => {
  const t = useTranslate();
  const evidenceByNumber = new Map(turn.evidence.map((item) => [item.number, item]));
  return (
    <p className="whitespace-pre-wrap break-words mu-body leading-relaxed text-mu-text">
      {splitAnswerCitations(turn.answer, turn.evidence.length).map((segment, index) => {
        if (segment.type === "text") return <span key={index}>{segment.text}</span>;
        return (
          <span key={index} className="whitespace-nowrap">
            {segment.numbers.map((number) => {
              const item = evidenceByNumber.get(number);
              if (!item) return <span key={number}>[{number}]</span>;
              return (
                <Link
                  key={number}
                  to={`/${item.memo}`}
                  aria-label={t("ask.citation-label", { number })}
                  className="mx-0.5 inline-block rounded-mu-sm bg-mu-hover px-1 align-super mu-caption tabular-nums text-mu-text-secondary hover:bg-mu-selected hover:text-mu-text"
                >
                  [{number}]
                </Link>
              );
            })}
          </span>
        );
      })}
    </p>
  );
};

const AskTurnItem = ({ turn }: { turn: AskTurn }) => {
  const t = useTranslate();
  const status = turn.conclusion?.status;
  const citedNumbers = turn.conclusion?.citedNumbers ?? [];
  return (
    <li className="flex flex-col gap-4">
      <h2 className="mu-label break-words text-mu-text">{turn.question}</h2>
      <div className="flex flex-col gap-2" aria-busy={turn.pending}>
        {turn.answer && <AnswerText turn={turn} />}
        {turn.pending && !turn.answer && (
          <p className="flex items-center gap-1.5 mu-caption text-mu-text-secondary">
            <Spinner size="sm" aria-hidden />
            {t("ask.thinking")}
          </p>
        )}
        {turn.error && (
          <p role="alert" className="flex items-baseline gap-1.5 mu-caption text-mu-danger">
            <CircleAlertIcon aria-hidden className="mu-icon-sm shrink-0 translate-y-0.5" />
            <span className="min-w-0 wrap-anywhere">{turn.error}</span>
          </p>
        )}
        {turn.stopped && !turn.error && <p className="mu-caption text-mu-text-secondary">{t("ask.stopped")}</p>}
        {status === AskStatus.NO_RELEVANT_MEMOS && <p className="mu-body text-mu-text-secondary">{t("ask.status-no-relevant-memos")}</p>}
        {status === AskStatus.UNCITED_ANSWER && (
          <p className="flex items-baseline gap-1.5 mu-caption text-mu-text-secondary">
            <CircleAlertIcon aria-hidden className="mu-icon-sm shrink-0 translate-y-0.5" />
            <span className="min-w-0 wrap-anywhere">{t("ask.status-uncited-answer")}</span>
          </p>
        )}
      </div>
      {turn.evidence.length > 0 && (
        <section className="flex flex-col gap-1.5" aria-label={t("ask.evidence-title")}>
          <h3 className="mu-label text-mu-text-secondary">{t("ask.evidence-title")}</h3>
          <ol className="flex flex-col gap-1.5">
            {turn.evidence.map((item) => (
              <EvidenceCard key={item.number} item={item} cited={citedNumbers.includes(item.number)} />
            ))}
          </ol>
        </section>
      )}
    </li>
  );
};

const Ask = () => {
  const t = useTranslate();
  const currentUser = useCurrentUser();
  const { profile } = useInstance();
  const { turns, pending, ask, stop, newConversation } = useAskMemos();
  const [question, setQuestion] = useState("");
  const [voiceCallOpen, setVoiceCallOpen] = useState(false);
  // Answering needs retrieval (an embedding model) and generation (a text model).
  const available = Boolean(currentUser && profile.aiFeatures?.semanticSearch && profile.aiFeatures?.tagSuggestions);
  // Voice calls add speech-to-text in front of the same question path.
  const voiceAvailable = Boolean(available && profile.aiFeatures?.transcription);
  const voiceTooltip = !available
    ? t("ask.unavailable")
    : !profile.aiFeatures?.transcription
      ? t("ask.voice-call-unavailable")
      : t("ask.voice-call");

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const query = question.trim();
    if (!available || pending || !query) return;
    setQuestion("");
    void ask(query);
  };

  return (
    <section className="min-h-full w-full">
      <div className="@container mx-auto w-full max-w-[48rem] pt-4 pb-16 sm:pt-10">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h1 className="flex items-center gap-2 mu-heading text-mu-text">
            <SparklesIcon aria-hidden className="mu-icon shrink-0 text-mu-text-secondary" />
            {t("ask.title")}
          </h1>
          {available && (
            <div className="flex flex-wrap items-center gap-2">
              <Button
                type="button"
                variant="neutral"
                icon={<PlusIcon />}
                disabled={pending || turns.length === 0}
                onClick={newConversation}
              >
                {t("ask.new-conversation")}
              </Button>
            </div>
          )}
        </div>
        <form className="mt-5 flex flex-col gap-2 sm:flex-row sm:items-start" onSubmit={submit}>
          <Input
            className="min-w-0 flex-1"
            value={question}
            maxLength={1024}
            placeholder={t("ask.input-placeholder")}
            aria-label={t("ask.input-placeholder")}
            disabled={!available}
            onChange={(event) => setQuestion(event.target.value)}
          />
          <div className="flex shrink-0 gap-2">
            <Tooltip.Root>
              <Tooltip.Trigger
                render={
                  <Button
                    type="button"
                    variant="neutral"
                    icon={<PhoneIcon />}
                    disabled={!voiceAvailable || pending}
                    focusableWhenDisabled
                    aria-label={t("ask.voice-call")}
                    onClick={() => setVoiceCallOpen(true)}
                  >
                    {t("ask.voice-call")}
                  </Button>
                }
              />
              <Tooltip.Popup>{voiceTooltip}</Tooltip.Popup>
            </Tooltip.Root>
            <Button type="submit" variant="primary" loading={pending} disabled={!available || pending || !question.trim()}>
              {t("ask.submit")}
            </Button>
            {pending && (
              <Button type="button" variant="neutral" onClick={stop}>
                {t("ask.stop")}
              </Button>
            )}
          </div>
        </form>
        {voiceCallOpen && voiceAvailable && (
          <AskVoiceCall turns={turns} pending={pending} onAsk={ask} onClose={() => setVoiceCallOpen(false)} />
        )}
        {!available ? (
          <p role="status" className="mt-5 rounded-mu-lg border border-mu-line bg-mu-well/40 px-4 py-3 mu-body text-mu-text-secondary">
            {t("ask.unavailable")}
          </p>
        ) : (
          turns.length > 0 && (
            <ol className="mt-8 flex flex-col gap-8">
              {turns.map((turn) => (
                <AskTurnItem key={turn.id} turn={turn} />
              ))}
            </ol>
          )
        )}
      </div>
    </section>
  );
};

export default Ask;
