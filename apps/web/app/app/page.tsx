// Landing for the product host. proxy.ts gates this path: signed-out
// visitors are redirected to /sign-in before this ever runs, so by the
// time we hit this component the request has a valid session cookie
// and the right move is straight to the dashboard.
import { redirect } from "next/navigation";

export default function ProductRoot() {
  redirect("/app/dashboard");
}
