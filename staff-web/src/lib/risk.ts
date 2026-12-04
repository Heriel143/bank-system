/** What each risk rule that holds a transfer means, for a reviewer. Limits are set by the risk team. */
export const riskReasons: Record<string, { title: string; explanation: string }> = {
  large_amount: {
    title: 'Large amount',
    explanation: 'This one transfer is at or above the amount that always needs a second look.',
  },
  new_recipient: {
    title: 'New recipient',
    explanation: 'The sender has never paid this account before, and the amount is above the first-time limit.',
  },
  new_wallet: {
    title: 'New account',
    explanation: 'The receiving account was opened very recently, and the amount is above the first-time limit.',
  },
  velocity_amount: {
    title: 'Too much in a day',
    explanation: 'With this transfer, the sender has sent more than the daily limit in the last 24 hours.',
  },
  velocity_unknown: {
    title: 'Recent activity unknown',
    explanation:
      "The sender's recent transfers couldn't be counted (the counter was unavailable), so it was held rather than let through.",
  },
}

export function riskReason(code: string): { title: string; explanation: string } {
  return riskReasons[code] ?? { title: code.replace(/_/g, ' '), explanation: 'A risk rule the portal doesn’t describe yet.' }
}
