"use client";

import { useState, type FormEvent } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useAuthStore } from "@/stores/auth";
import { Activity, Eye, EyeOff } from "lucide-react";
import toast from "react-hot-toast";

export default function RegisterPage() {
  const router = useRouter();
  const { register, isLoading } = useAuthStore();
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [showPassword, setShowPassword] = useState(false);

  async function handleSubmit(e: FormEvent) {
    e.preventDefault();
    if (password.length < 8) {
      toast.error("Password must be at least 8 characters");
      return;
    }
    try {
      await register(email, password, name);
      router.push("/overview");
    } catch {
      toast.error("Registration failed");
    }
  }

  return (
    <div className="space-y-6 animate-fade-in">
      <div className="text-center space-y-2">
        <Activity className="w-7 h-7 text-secondary mx-auto" />
        <h1 className="text-lg font-semibold text-on-surface tracking-tight">
          <span className="text-gradient-brand">OBSERVABILITY ENGINE</span>
        </h1>
        <p className="text-xs text-outline font-mono">
          CREATE ACCOUNT / NODE_CLUSTER_01
        </p>
      </div>

      <form onSubmit={handleSubmit} className="space-y-3">
        <div>
          <label
            htmlFor="name"
            className="block text-xs text-on-surface-variant mb-1 font-medium"
          >
            Name
          </label>
          <input
            id="name"
            data-testid="register-name"
            type="text"
            required
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="Operator name"
            className="w-full bg-surface-container-low text-on-surface text-sm py-2 px-3 rounded outline-none focus:bg-surface-container placeholder:text-outline transition-colors"
          />
        </div>

        <div>
          <label
            htmlFor="email"
            className="block text-xs text-on-surface-variant mb-1 font-medium"
          >
            Email
          </label>
          <input
            id="email"
            data-testid="register-email"
            type="email"
            required
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            placeholder="operator@cluster.io"
            className="w-full bg-surface-container-low text-on-surface text-sm py-2 px-3 rounded outline-none focus:bg-surface-container placeholder:text-outline transition-colors"
          />
        </div>

        <div>
          <label
            htmlFor="password"
            className="block text-xs text-on-surface-variant mb-1 font-medium"
          >
            Password
          </label>
          <div className="relative">
            <input
              id="password"
              data-testid="register-password"
              type={showPassword ? "text" : "password"}
              required
              minLength={8}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="Min. 8 characters"
              className="w-full bg-surface-container-low text-on-surface text-sm py-2 px-3 pr-9 rounded outline-none focus:bg-surface-container placeholder:text-outline transition-colors"
            />
            <button
              type="button"
              data-testid="register-toggle-password"
              onClick={() => setShowPassword(!showPassword)}
              className="absolute right-2.5 top-1/2 -translate-y-1/2 text-outline hover:text-on-surface-variant"
            >
              {showPassword ? (
                <EyeOff className="w-4 h-4" />
              ) : (
                <Eye className="w-4 h-4" />
              )}
            </button>
          </div>
        </div>

        <button
          type="submit"
          data-testid="register-submit"
          disabled={isLoading}
          className="w-full py-2.5 bg-primary-container text-on-primary-container text-sm font-medium rounded hover:brightness-110 transition-all disabled:opacity-50 disabled:cursor-not-allowed"
        >
          {isLoading ? "Creating account..." : "Create Account"}
        </button>
      </form>

      <p className="text-center text-xs text-on-surface-variant">
        Already registered?{" "}
        <Link
          href="/login"
          data-testid="register-login-link"
          className="text-primary hover:underline"
        >
          Sign In
        </Link>
      </p>
    </div>
  );
}
