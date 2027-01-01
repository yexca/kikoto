import { useEffect, useRef, useState } from "react";

import { useNativePrivacySettings } from "@/hooks/useNativePrivacySettings";
import { createEffectScope } from "@/lib/effectScope";
import { addNativeOutputListener, nativeOutputIsPhoneSpeaker, supportsNativePrivacy } from "@/lib/nativePrivacy";

import { createSpeakerPlaybackGuard } from "./speakerPlaybackGuard";
import type { PlaybackRefs } from "./usePlaybackEngine";

const allowPlaybackStart = () => true;

/**
 * Installs the speaker confirmation as the engine's start guard.
 * Every start passes through that guard, so player buttons, queue actions,
 * notification and lock screen controls, and media keys all wait for the same
 * confirmation in the app.
 */
export function useSpeakerPlaybackGuard({ refs, play }: { refs: PlaybackRefs; play: () => void }) {
  const { settings } = useNativePrivacySettings();
  const [confirming, setConfirming] = useState(false);
  // Until the shell answers, the default (on) applies.
  const enabledRef = useRef(supportsNativePrivacy() && settings.speakerConfirm);
  const playRef = useRef(play);
  const [guard] = useState(() =>
    createSpeakerPlaybackGuard({
      isEnabled: () => enabledRef.current,
      queryPhoneSpeaker: nativeOutputIsPhoneSpeaker,
      requestConfirmation: () => setConfirming(true),
      dismissConfirmation: () => setConfirming(false),
      replay: () => playRef.current(),
    }),
  );

  useEffect(() => {
    enabledRef.current = supportsNativePrivacy() && settings.speakerConfirm;
    playRef.current = play;
  });

  useEffect(() => {
    if (!supportsNativePrivacy()) return;
    const scope = createEffectScope();
    scope.load(() => nativeOutputIsPhoneSpeaker(), {
      onSuccess: (phoneSpeaker) => guard.initializeOutput(phoneSpeaker),
    });
    scope.listen(
      () => addNativeOutputListener(guard.outputChanged),
      (remove) => remove(),
    );
    return scope.cancel;
  }, [guard]);

  useEffect(() => {
    const startGuardRef = refs.playbackStartGuardRef;
    const acceptSpeakerRef = refs.acceptSpeakerRef;
    startGuardRef.current = guard.allowStart;
    acceptSpeakerRef.current = guard.accept;
    return () => {
      startGuardRef.current = allowPlaybackStart;
      acceptSpeakerRef.current = () => {};
    };
  }, [guard, refs]);

  return { confirming, confirm: guard.confirm, cancel: () => setConfirming(false) };
}
