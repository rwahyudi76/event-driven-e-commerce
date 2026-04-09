import axios, { type AxiosInstance, type AxiosError } from "axios";

const BASE_URL =
  process.env.NEXT_PUBLIC_GATEWAY_URL || "http://localhost:8080";

const api: AxiosInstance = axios.create({
  baseURL: BASE_URL,
  headers: {
    "Content-Type": "application/json",
  },
  timeout: 15000,
});

api.interceptors.request.use((config) => {
  if (typeof window !== "undefined") {
    const token = localStorage.getItem("ede_token");
    if (token) {
      config.headers.Authorization = `Bearer ${token}`;
    }
  }
  return config;
});

api.interceptors.response.use(
  (response) => response,
  (error: AxiosError) => {
    if (error.response?.status === 401 && typeof window !== "undefined") {
      localStorage.removeItem("ede_token");
      window.location.href = "/login";
    }
    return Promise.reject(error);
  }
);

// Auth
export const authApi = {
  register: (data: { email: string; password: string; name: string }) =>
    api.post("/api/v1/register", data),
  login: (data: { email: string; password: string }) =>
    api.post("/api/v1/login", data),
};

// Products
export const productsApi = {
  list: (params?: { page?: number; limit?: number }) =>
    api.get("/api/v1/products", { params }),
  create: (data: { name: string; price: number; stock: number }) =>
    api.post("/api/v1/products", data),
};

// Orders
export const ordersApi = {
  list: (params?: { page?: number; limit?: number }) =>
    api.get("/api/v1/orders", { params }),
  get: (id: string) => api.get(`/api/v1/orders/${id}`),
  create: (data: {
    product_id: string;
    quantity: number;
    shipping_address: string;
  }) => api.post("/api/v1/orders", data),
};

// Health & Metrics
export const systemApi = {
  health: () => api.get("/health"),
  metrics: () => api.get("/metrics"),
};

export default api;
