// Keep in sync with internal/studio/store/store.go slugPattern.
export const SLUG_PATTERN = /^[a-z0-9]([a-z0-9_-]{0,61}[a-z0-9])?$/;

export function isValidSlug(value: string): boolean {
  return SLUG_PATTERN.test(value.trim());
}
