import { useState, useEffect } from "react";
import { useParams } from "react-router-dom";
import { Button } from "@/components/ui/button";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import Panel from "@/components/Panel";
import EmailAddress from "./EmailAddress";
import SignInMethods from "./SignInMethods";
import { useUserStore } from "@/lib/store";
import {
  Copy,
  Eye,
  EyeOff,
  KeyRound,
  KeySquare,
  LoaderCircle,
  User,
} from "lucide-react";
import { toast } from "sonner";
import { copyCodeToClipboard } from "@/lib/utils";

export default function MyAccount() {
  const { team } = useParams<{ team: string }>();
  const { currentUser, setCurrentUser, authConfig } = useUserStore();

  const refetchCurrentUser = async () => {
    if (!team) return;
    try {
      const response = await fetch("/api/v1/user/me", {
        headers: {
          "Content-Type": "application/json",
          "x-team-slug": team,
        },
      });
      if (response.ok) {
        const userData = await response.json();
        setCurrentUser(userData);
      }
    } catch (err) {
      console.error("Failed to refetch user:", err);
    }
  };

  const [firstName, setFirstName] = useState("");
  const [lastName, setLastName] = useState("");
  const [currentPassword, setCurrentPassword] = useState("");
  const [currentPasswordError, setCurrentPasswordError] = useState("");
  const [password, setPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [passwordError, setPasswordError] = useState("");

  const [isUpdating, setIsUpdating] = useState(false);
  const [isChangingPassword, setIsChangingPassword] = useState(false);
  const [isRotatingSecretKey, setIsRotatingSecretKey] = useState(false);
  const [secretKeyVisible, setSecretKeyVisible] = useState(false);

  useEffect(() => {
    if (currentUser) {
      setFirstName(currentUser?.user?.first_name || "");
      setLastName(currentUser?.user?.last_name || "");
    }
  }, [currentUser]);

  const updateProfile = async () => {
    setIsUpdating(true);
    try {
      const res = await fetch("/api/v1/user/me/update", {
        method: "PATCH",
        headers: {
          "Content-Type": "application/json",
          "x-team-slug": team || "",
        },
        body: JSON.stringify({
          first_name: firstName,
          last_name: lastName,
        }),
      });

      if (res.ok) {
        toast.success("Profile updated");
        await refetchCurrentUser(); // Refetch user data after profile update
      } else {
        toast.error("Something went wrong");
      }
    } catch (err) {
      console.error(err);
      toast.error("Something went wrong");
    } finally {
      setIsUpdating(false);
    }
  };

  const changePassword = async () => {
    setPasswordError("");
    setCurrentPasswordError("");

    if (password !== confirmPassword) {
      setPasswordError("Passwords do not match");
      return;
    }

    setIsChangingPassword(true);

    try {
      const res = await fetch("/api/v1/user/me/change-password", {
        method: "PATCH",
        headers: {
          "Content-Type": "application/json",
          "x-team-slug": team || "",
        },
        body: JSON.stringify({ current_password: currentPassword, password }),
      });

      if (res.ok) {
        toast.success(
          hasPassword
            ? "Password changed. Your other sessions are signed out."
            : "Password added. Your other sessions are signed out.",
        );
        setCurrentPassword("");
        setPassword("");
        setConfirmPassword("");
        await refetchCurrentUser();
      } else {
        const data = await res.json();
        setCurrentPasswordError(data.current_password ?? "");
        setPasswordError(data.error ?? "");
      }
    } catch (err) {
      console.error(err);
      toast.error("Something went wrong");
    } finally {
      setIsChangingPassword(false);
    }
  };

  const rotateSecretKey = async () => {
    setIsRotatingSecretKey(true);
    try {
      const res = await fetch("/api/v1/user/me/rotate-secret-key", {
        method: "PATCH",
        headers: {
          "Content-Type": "application/json",
          "x-team-slug": team || "",
        },
      });

      if (res.ok) {
        toast.success("New secret key generated");
        await refetchCurrentUser(); // Refetch user data after key rotation
      } else {
        toast.error("Something went wrong");
      }
    } catch (err) {
      console.error(err);
      toast.error("Something went wrong");
    } finally {
      setIsRotatingSecretKey(false);
    }
  };

  const copySecretKey = () => {
    if (currentUser?.secret_key) {
      copyCodeToClipboard(String(currentUser.secret_key), "Secret key copied");
    }
  };

  const hasPassword = currentUser?.user?.has_password ?? true;
  const secretKey = currentUser?.secret_key ? String(currentUser.secret_key) : "";

  return (
    <div className="max-w-3xl space-y-6">
      <Panel
        icon={<User />}
        title="Profile"
        description="Your name as it appears to the rest of the team."
      >
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div className="space-y-2">
            <Label htmlFor="first_name">First name</Label>
            <Input
              type="text"
              id="first_name"
              autoComplete="given-name"
              placeholder="Ada"
              value={firstName}
              onChange={(e) => setFirstName(e.target.value)}
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor="last_name">Last name</Label>
            <Input
              type="text"
              id="last_name"
              autoComplete="family-name"
              placeholder="Lovelace"
              value={lastName}
              onChange={(e) => setLastName(e.target.value)}
            />
          </div>
        </div>

        <Button onClick={updateProfile} disabled={isUpdating}>
          {isUpdating && <LoaderCircle className="animate-spin" />}
          Save profile
        </Button>
      </Panel>

      {authConfig?.hosted && currentUser && (
        <EmailAddress
          email={currentUser.user.email}
          onChanged={refetchCurrentUser}
        />
      )}

      <SignInMethods />

      {authConfig?.password_enabled && (
        <Panel
          icon={<KeySquare />}
          title="Password"
          description="Used to sign in to this console. Changing it signs out your other sessions."
        >
          {hasPassword && (
            <div className="space-y-2">
              <Label htmlFor="current_password">Current password</Label>
              <Input
                type="password"
                id="current_password"
                autoComplete="current-password"
                className="sm:max-w-[calc(50%-0.5rem)]"
                value={currentPassword}
                onChange={(e) => setCurrentPassword(e.target.value)}
                aria-invalid={currentPasswordError ? true : undefined}
                aria-describedby={
                  currentPasswordError ? "current-password-error" : undefined
                }
              />
              {currentPasswordError && (
                <p
                  id="current-password-error"
                  role="alert"
                  className="text-xs text-destructive"
                >
                  {currentPasswordError}
                </p>
              )}
            </div>
          )}
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div className="space-y-2">
              <Label htmlFor="password">New password</Label>
              <Input
                type="password"
                id="password"
                autoComplete="new-password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
              />
            </div>

            <div className="space-y-2">
              <Label htmlFor="confirm_password">Confirm password</Label>
              <Input
                type="password"
                id="confirm_password"
                autoComplete="new-password"
                value={confirmPassword}
                onChange={(e) => setConfirmPassword(e.target.value)}
                aria-invalid={passwordError ? true : undefined}
                aria-describedby={passwordError ? "confirm-password-error" : undefined}
              />
              {passwordError && (
                <p
                  id="confirm-password-error"
                  role="alert"
                  className="text-sm text-destructive"
                >
                  {passwordError}
                </p>
              )}
            </div>
          </div>

          <Button
            onClick={changePassword}
            disabled={
              isChangingPassword || !password || (hasPassword && !currentPassword)
            }
          >
            {isChangingPassword && (
              <LoaderCircle className="animate-spin" />
            )}
            {hasPassword ? "Update password" : "Add password"}
          </Button>
        </Panel>
      )}

      <Panel
        icon={<KeyRound />}
        title="Client secret key"
        description={`Signs the Portr client in to ${team}. Keep it to yourself.`}
      >
        <div className="flex gap-2">
          <div className="relative flex-1">
            {/* Masked by default: this is a live credential and the console is
                often open on a shared screen. */}
            <Input
              type={secretKeyVisible ? "text" : "password"}
              readOnly
              aria-label="Client secret key"
              value={secretKey}
              className="pr-11 font-mono text-[13px] max-sm:text-base"
            />
            <Button
              variant="ghost"
              size="icon"
              aria-label={secretKeyVisible ? "Hide secret key" : "Show secret key"}
              aria-pressed={secretKeyVisible}
              className="absolute top-0 right-0"
              onClick={() => setSecretKeyVisible((visible) => !visible)}
            >
              {secretKeyVisible ? (
                <EyeOff />
              ) : (
                <Eye />
              )}
            </Button>
          </div>
          <Button
            variant="outline"
            onClick={copySecretKey}
          >
            <Copy />
            Copy
          </Button>
        </div>

        <div className="flex flex-wrap items-center gap-3">
          <AlertDialog>
            <AlertDialogTrigger asChild>
              <Button variant="outline" disabled={isRotatingSecretKey}>
                {isRotatingSecretKey && (
                  <LoaderCircle className="animate-spin" />
                )}
                Rotate key
              </Button>
            </AlertDialogTrigger>
            <AlertDialogContent>
              <AlertDialogHeader>
                <AlertDialogTitle>Rotate your secret key?</AlertDialogTitle>
                <AlertDialogDescription>
                  The current key stops working immediately. Every machine using
                  it has to be signed in again with the new key before it can
                  open a tunnel.
                </AlertDialogDescription>
              </AlertDialogHeader>
              <AlertDialogFooter>
                <AlertDialogCancel>Cancel</AlertDialogCancel>
                <AlertDialogAction onClick={rotateSecretKey}>
                  Rotate key
                </AlertDialogAction>
              </AlertDialogFooter>
            </AlertDialogContent>
          </AlertDialog>
          <p className="text-sm text-muted-foreground">
            Rotating invalidates the previous key immediately.
          </p>
        </div>
      </Panel>
    </div>
  );
}

