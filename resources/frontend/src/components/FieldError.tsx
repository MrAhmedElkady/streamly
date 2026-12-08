export function FieldError({ id, message }: { id?: string; message?: string }) {
  if (!message) return null
  return (
    <p id={id} className="text-xs text-status-fail">
      {message}
    </p>
  )
}

/** Copies server-side field errors onto a react-hook-form instance. */
export function applyServerErrors(
  fields: Record<string, string[]>,
  setError: (name: never, error: { message: string }) => void,
): boolean {
  let applied = false
  for (const [name, messages] of Object.entries(fields)) {
    if (messages[0]) {
      setError(name as never, { message: messages[0] })
      applied = true
    }
  }
  return applied
}
