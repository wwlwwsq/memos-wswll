import { useCallback, useEffect, useRef, useState } from "react";

const speechLanguageFor = (text: string): string => (/[\u3400-\u9fff]/.test(text) ? "zh-CN" : "en-US");
const getSynthesis = (): SpeechSynthesis | undefined => (typeof window !== "undefined" ? window.speechSynthesis : undefined);

/** Reads text aloud with the browser's speech synthesis, when the browser has one. */
export const useSpeechSynthesis = () => {
  const supported = typeof window !== "undefined" && "speechSynthesis" in window && typeof SpeechSynthesisUtterance !== "undefined";
  const [speaking, setSpeaking] = useState(false);
  const utteranceRef = useRef<SpeechSynthesisUtterance | null>(null);

  const cancel = useCallback(() => {
    const synthesis = getSynthesis();
    if (!supported || !synthesis) return;
    utteranceRef.current = null;
    synthesis.cancel();
    setSpeaking(false);
  }, [supported]);

  const speak = useCallback(
    (text: string): boolean => {
      const synthesis = getSynthesis();
      if (!supported || !synthesis) return false;
      const content = text.trim();
      if (!content) return false;

      utteranceRef.current = null;
      synthesis.cancel();

      const utterance = new SpeechSynthesisUtterance(content);
      const language = speechLanguageFor(content);
      utterance.lang = language;
      utterance.rate = 1.05;
      const voices = synthesis.getVoices?.() ?? [];
      const prefix = language.slice(0, 2).toLowerCase();
      const voice =
        voices.find((item) => item.lang.toLowerCase() === language.toLowerCase()) ??
        voices.find((item) => item.lang.toLowerCase().startsWith(prefix));
      if (voice) utterance.voice = voice;
      utterance.onend = () => {
        if (utteranceRef.current === utterance) {
          utteranceRef.current = null;
          setSpeaking(false);
        }
      };
      utterance.onerror = () => {
        if (utteranceRef.current === utterance) {
          utteranceRef.current = null;
          setSpeaking(false);
        }
      };

      utteranceRef.current = utterance;
      setSpeaking(true);
      synthesis.speak(utterance);
      return true;
    },
    [supported],
  );

  useEffect(
    () => () => {
      utteranceRef.current = null;
      getSynthesis()?.cancel();
    },
    [],
  );

  return { supported, speaking, speak, cancel };
};
