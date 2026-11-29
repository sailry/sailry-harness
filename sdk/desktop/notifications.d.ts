/**
 * Information-only feedback scoped to this live view.
 *
 * Runtime limits: at most 16 active toasts per plugin instance, trimmed
 * non-empty `id` and `message` (<= 4096 bytes), `action.label` <= 512 bytes,
 * and `code` only valid when `kind` is `"error"` (lowercase snake_case <= 64 chars).
 */
export function toast(value: {
  id: string;
  message: string;
  /** "success" is accepted as a compatibility alias for "info". */
  kind: "info" | "success" | "error";
  /**
   * Why an error toast was shown: a protocol-style lowercase snake_case code
   * (<= 64 chars, only valid when `kind` is `"error"`), such as `unavailable`.
   * The error toast is logged under its id and code, not its message.
   */
  code?: string;
  /** Pass through the same Node fault's `report_ref` and `code`; the view verifies the pair against its received faults. */
  report_ref?: string;
  /** @deprecated Legacy v1 metadata is accepted and ignored (`action.label` <= 512 bytes). */
  action?: {id: string; label: string};
}): void;
export function dismissToast(id: string): void;
/** @deprecated The legacy stream ends when the live view closes. */
export function nextToastEvent(): Promise<{id: string; action: string}>;
