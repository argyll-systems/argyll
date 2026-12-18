import React, { useCallback, useEffect, useState } from "react";
import Spinner from "@/app/components/atoms/Spinner";
import ErrorFallback from "@/app/components/molecules/ErrorFallback";
import { useT } from "@/app/i18n";
import { signInAgain, useAuthStore } from "@/app/store/authStore";
import styles from "./AuthGate.module.css";

interface AuthGateProps {
  children: React.ReactNode;
}

// Renders the app once the user is signed in, or right away when login is off
const AuthGate: React.FC<AuthGateProps> = ({ children }) => {
  const t = useT();
  const isReady = useAuthStore((state) => state.isReady);
  const start = useAuthStore((state) => state.start);
  const logout = useAuthStore((state) => state.logout);
  const redirectError = useAuthStore((state) => state.redirectError);
  const [startError, setStartError] = useState<Error | null>(null);
  const error = redirectError ?? startError;
  const isSignOut = useAuthStore((state) => state.isSigningOut);

  useEffect(() => {
    start().catch((err: unknown) =>
      setStartError(err instanceof Error ? err : new Error(String(err)))
    );
  }, [start]);

  const handleRetry = useCallback(() => {
    setStartError(null);
    if (isSignOut) void logout();
    else void signInAgain();
  }, [isSignOut, logout]);

  if (error) {
    return (
      <ErrorFallback
        error={error}
        resetError={handleRetry}
        title={t(isSignOut ? "auth.signOutFailedTitle" : "auth.failedTitle")}
        description={t(
          isSignOut ? "auth.signOutFailedDescription" : "auth.failedDescription"
        )}
      />
    );
  }
  if (!isReady) {
    return (
      <div
        className={styles.pending}
        role="status"
        aria-label={t(isSignOut ? "auth.signingOut" : "auth.signingIn")}
      >
        <Spinner />
      </div>
    );
  }
  return <>{children}</>;
};

export default AuthGate;
