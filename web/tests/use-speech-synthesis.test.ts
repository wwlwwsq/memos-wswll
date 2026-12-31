import { act, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { useSpeechSynthesis } from "@/hooks/useSpeechSynthesis";

class FakeUtterance {
  lang = "";
  rate = 1;
  voice: unknown = null;
  onend: (() => void) | null = null;
  onerror: (() => void) | null = null;

  constructor(readonly text: string) {}
}

const createSpeech = () => {
  const voices = [
    { lang: "zh-CN", name: "Chinese" },
    { lang: "en-US", name: "English" },
  ];
  const spoken: FakeUtterance[] = [];
  const speech = {
    speak: vi.fn((utterance: FakeUtterance) => {
      spoken.push(utterance);
    }),
    cancel: vi.fn(),
    getVoices: vi.fn(() => voices as unknown as SpeechSynthesisVoice[]),
  };
  return { speech, spoken, voices };
};

describe("useSpeechSynthesis", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("reports unsupported when the browser has no speech synthesis", () => {
    vi.stubGlobal("speechSynthesis", undefined);
    vi.stubGlobal("SpeechSynthesisUtterance", undefined);
    const { result } = renderHook(() => useSpeechSynthesis());

    expect(result.current.supported).toBe(false);
    expect(result.current.speak("hello")).toBe(false);
    expect(result.current.speaking).toBe(false);
  });

  it("reads Chinese with a Chinese voice and clears speaking when the utterance ends", () => {
    const { speech, spoken, voices } = createSpeech();
    vi.stubGlobal("speechSynthesis", speech);
    vi.stubGlobal("SpeechSynthesisUtterance", FakeUtterance);
    const { result, unmount } = renderHook(() => useSpeechSynthesis());
    expect(result.current.supported).toBe(true);

    let accepted = false;
    act(() => {
      accepted = result.current.speak("今天写了什么");
    });
    expect(accepted).toBe(true);
    expect(result.current.speaking).toBe(true);
    const utterance = spoken[0] as FakeUtterance;
    expect(utterance.text).toBe("今天写了什么");
    expect(utterance.lang).toBe("zh-CN");
    expect(utterance.rate).toBe(1.05);
    expect(utterance.voice).toEqual(voices[0]);

    act(() => {
      utterance.onend?.();
    });
    expect(result.current.speaking).toBe(false);
    unmount();
  });

  it("reads English with an English voice and ignores a superseded utterance", () => {
    const { speech, spoken, voices } = createSpeech();
    vi.stubGlobal("speechSynthesis", speech);
    vi.stubGlobal("SpeechSynthesisUtterance", FakeUtterance);
    const { result } = renderHook(() => useSpeechSynthesis());

    act(() => {
      result.current.speak("What's next?");
    });
    const first = spoken[0] as FakeUtterance;
    expect(first.lang).toBe("en-US");
    expect(first.voice).toEqual(voices[1]);

    act(() => {
      result.current.speak("另一个问题");
    });
    // Starting a new utterance cancels the one already playing.
    expect(speech.cancel).toHaveBeenCalledTimes(2);
    expect(result.current.speaking).toBe(true);

    act(() => {
      first.onend?.();
    });
    expect(result.current.speaking).toBe(true);

    act(() => {
      result.current.cancel();
    });
    expect(speech.cancel).toHaveBeenCalledTimes(3);
    expect(result.current.speaking).toBe(false);
  });

  it("ignores blank text and cancels speech on unmount", () => {
    const { speech } = createSpeech();
    vi.stubGlobal("speechSynthesis", speech);
    vi.stubGlobal("SpeechSynthesisUtterance", FakeUtterance);
    const { result, unmount } = renderHook(() => useSpeechSynthesis());

    let accepted = true;
    act(() => {
      accepted = result.current.speak("   ");
    });
    expect(accepted).toBe(false);
    expect(speech.speak).not.toHaveBeenCalled();

    act(() => {
      result.current.speak("hello");
    });
    unmount();
    expect(speech.cancel).toHaveBeenCalled();
  });
});
