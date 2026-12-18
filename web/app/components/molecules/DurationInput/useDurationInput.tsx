import React, { useState, useEffect, useCallback, useMemo } from "react";
import { compileLanguage } from "enhanced-ms";
import {
  type DurationMs,
  formatDuration,
  useLocaleMs,
} from "@/app/hooks/useLocaleMs";
import { parseUserDuration } from "@/utils/durationUtils";

export interface DurationInputState {
  inputValue: string;
  isValid: boolean;
  isFocused: boolean;
  placeholder: string | null;
  handlers: {
    onChange: (e: React.ChangeEvent<HTMLInputElement>) => void;
    onFocus: () => void;
    onBlur: () => void;
  };
}

const reformatInput = (ms: DurationMs, input: string): string | null => {
  try {
    const parsed = ms(input);
    if (parsed !== null && parsed >= 0) {
      return ms(parsed) || null;
    }
  } catch (err) {}
  return null;
};

export const useDurationInput = (
  value: number,
  onChange: (milliseconds: number) => void,
  placeholderMs?: number,
  showAllUnits = false
): DurationInputState => {
  const { languageDefinition, ms } = useLocaleMs(showAllUnits);
  const language = useMemo(
    () => compileLanguage(languageDefinition),
    [languageDefinition]
  );
  const [inputValue, setInputValue] = useState("");
  const [isValid, setIsValid] = useState(true);
  const [isFocused, setIsFocused] = useState(false);
  const hasLocalEditRef = React.useRef(false);

  useEffect(() => {
    if (!isFocused || !hasLocalEditRef.current) {
      setInputValue(formatDuration(ms, value));
      setIsValid(true);
      hasLocalEditRef.current = false;
    }
  }, [value, isFocused, ms]);

  const handleChange = useCallback(
    (e: React.ChangeEvent<HTMLInputElement>) => {
      const input = e.target.value;
      setInputValue(input);
      hasLocalEditRef.current = true;

      const result = parseUserDuration(input, language, ms);
      setIsValid(result.valid);
      if (result.valid) {
        onChange(result.ms);
      }
    },
    [language, ms, onChange]
  );

  const handleFocus = useCallback(() => {
    setIsFocused(true);
  }, []);

  const handleBlur = useCallback(() => {
    setIsFocused(false);
    hasLocalEditRef.current = false;
    const trimmed = inputValue.trim();
    const reformatted = isValid && trimmed ? reformatInput(ms, trimmed) : null;
    if (reformatted) {
      setInputValue(reformatted);
      return;
    }
    setInputValue(formatDuration(ms, value));
    setIsValid(true);
  }, [inputValue, isValid, ms, value]);

  return {
    inputValue,
    isValid,
    isFocused,
    placeholder: placeholderMs ? (ms(placeholderMs) ?? null) : null,
    handlers: {
      onChange: handleChange,
      onFocus: handleFocus,
      onBlur: handleBlur,
    },
  };
};
