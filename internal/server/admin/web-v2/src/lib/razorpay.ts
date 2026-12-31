const CHECKOUT_SCRIPT = "https://checkout.razorpay.com/v1/checkout.js"

export interface CheckoutSubscription {
  key_id: string
  subscription_id: string
}

export interface CheckoutPayment {
  razorpay_subscription_id: string
  razorpay_payment_id: string
  razorpay_signature: string
}

interface Checkout {
  open: () => void
  on: (
    event: "payment.failed",
    handler: (response: { error?: { description?: string } }) => void,
  ) => void
}

declare global {
  interface Window {
    Razorpay?: new (options: Record<string, unknown>) => Checkout
  }
}

let loading: Promise<void> | null = null

/** Loaded on the first payment, so no other page contacts Razorpay. */
function loadCheckout() {
  if (window.Razorpay) return Promise.resolve()
  loading ??= new Promise<void>((resolve, reject) => {
    const script = document.createElement("script")
    script.src = CHECKOUT_SCRIPT
    script.onload = () => resolve()
    script.onerror = () => {
      loading = null
      script.remove()
      reject(new Error("The payment window could not load. Try again."))
    }
    document.head.append(script)
  })
  return loading
}

/**
 * Opens Razorpay's payment window. Resolves with the payment, or null when the
 * person closes the window. A failed attempt keeps the window open for another
 * try, so it is only reported through onFailedAttempt.
 */
export async function openCheckout(
  subscription: CheckoutSubscription,
  details: { description: string; email?: string },
  onFailedAttempt: (message: string) => void,
): Promise<CheckoutPayment | null> {
  await loadCheckout()
  const Razorpay = window.Razorpay
  if (!Razorpay) throw new Error("The payment window could not load. Try again.")

  return new Promise((resolve) => {
    const checkout = new Razorpay({
      key: subscription.key_id,
      subscription_id: subscription.subscription_id,
      name: "Portr",
      description: details.description,
      prefill: { email: details.email },
      handler: (payment: CheckoutPayment) => resolve(payment),
      modal: { ondismiss: () => resolve(null) },
    })
    checkout.on("payment.failed", ({ error }) =>
      onFailedAttempt(error?.description || "The payment failed. Try again."),
    )
    checkout.open()
  })
}
