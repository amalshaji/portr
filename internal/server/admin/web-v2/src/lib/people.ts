interface Person {
  email: string
  first_name?: string
  last_name?: string
}

/** The name people see, or the email address when there is none. */
export const personName = ({ first_name, last_name, email }: Person) =>
  [first_name, last_name].filter(Boolean).join(" ") || email

/** One or two letters for the round picture: "Asha Rao" is AR. */
export const initials = (person: Person) =>
  personName(person)
    .split(/[\s@]+/)
    .slice(0, 2)
    .map((word) => word.charAt(0).toUpperCase())
    .join("")
