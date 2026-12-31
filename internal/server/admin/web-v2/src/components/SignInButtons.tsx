import { Github } from "lucide-react"
import { Button } from "@/components/ui/button"

export function GoogleLogo() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path
        fill="#4285F4"
        d="M23.5 12.27c0-.85-.08-1.67-.22-2.45H12v4.64h6.45a5.52 5.52 0 0 1-2.39 3.62v3h3.87c2.26-2.09 3.57-5.17 3.57-8.81Z"
      />
      <path
        fill="#34A853"
        d="M12 24c3.24 0 5.96-1.07 7.94-2.91l-3.87-3.01c-1.08.72-2.45 1.15-4.07 1.15-3.13 0-5.78-2.11-6.73-4.96H1.27v3.11A12 12 0 0 0 12 24Z"
      />
      <path
        fill="#FBBC05"
        d="M5.27 14.27a7.2 7.2 0 0 1 0-4.54V6.62h-4a12 12 0 0 0 0 10.76l4-3.11Z"
      />
      <path
        fill="#EA4335"
        d="M12 4.77c1.76 0 3.35.61 4.6 1.8l3.43-3.44A11.5 11.5 0 0 0 12 0 12 12 0 0 0 1.27 6.62l4 3.11C6.22 6.88 8.87 4.77 12 4.77Z"
      />
    </svg>
  )
}

// White in either theme, with a stronger outline than other buttons.
export const providerButton =
  "w-full border border-[#c9c9c9] bg-white text-black hover:bg-[#f2f2f2]"

/** GitHub and Google, leading back to `next` on this server. */
export default function SignInButtons({
  github = true,
  google = true,
  next,
}: {
  github?: boolean
  google?: boolean
  next?: string | null
}) {
  const query = next ? `?next=${encodeURIComponent(next)}` : ""

  return (
    <div className="space-y-2.5">
      {github && (
        <Button size="lg" asChild className={providerButton}>
          <a href={`/api/v1/auth/github${query}`}>
            <Github />
            Continue with GitHub
          </a>
        </Button>
      )}
      {google && (
        <Button size="lg" asChild className={providerButton}>
          <a href={`/api/v1/auth/google${query}`}>
            <GoogleLogo />
            Continue with Google
          </a>
        </Button>
      )}
    </div>
  )
}
