import { cn } from "@/lib/utils"

/** The brand mark drawn inline, so its dark parts follow the text colour. */
export default function PortrMark({ className }: { className?: string }) {
  return (
    <svg
      viewBox="0 0 64 64"
      aria-hidden="true"
      className={cn("size-6 shrink-0", className)}
    >
      <path
        d="M20.8 49.8A24.5 24.5 0 1 1 43.2 49.8L38.6 37.4a11.5 11.5 0 1 0-13.2 0Z"
        fill="currentColor"
      />
      <path
        d="m29.5 34.5-3 8.5h11l-3-8.5ZM26.5 45l-5.7 14.3Q32 64 43.2 59.3L37.5 45Z"
        fill="var(--live)"
      />
      <path
        d="m32 29-3.2 5.4q-.6 1.1.7 1.1h5q1.3 0 .7-1.1Z"
        fill="currentColor"
      />
    </svg>
  )
}
