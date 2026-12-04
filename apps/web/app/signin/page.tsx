import type { Metadata } from "next";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { signInAction } from "./actions";

export const metadata: Metadata = { title: "Sign in · PLM" };

export default function SignInPage() {
  return (
    <main id="main" className="flex min-h-dvh items-center justify-center p-4">
      <Card className="w-full max-w-sm">
        <CardHeader>
          <CardTitle className="text-xl"><h1>Sign in to PLM</h1></CardTitle>
          <CardDescription>Use your organization account through Keycloak.</CardDescription>
        </CardHeader>
        <CardContent>
          <form action={signInAction}>
            <Button type="submit" className="w-full">
              Sign in with Keycloak
            </Button>
          </form>
        </CardContent>
      </Card>
    </main>
  );
}
