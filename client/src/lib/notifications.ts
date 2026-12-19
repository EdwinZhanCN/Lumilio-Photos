// web/'s GlobalContext notifications: every message the app shows is also
// kept here, newest first (at most 200), for the top bar's Notifications.
// Kept in memory for the session, as in web/.
import { signal } from "nsh";

export type Notification = { id: number; message: string; tone: string; createdAt: number; read: boolean };

export const notifications = signal<Notification[]>([]);
let nextId = 1;

export function addNotification(message: string, tone = "neutral") {
  const trimmed = message.trim();
  if (!trimmed) return;
  notifications.set([{ id: nextId++, message: trimmed, tone, createdAt: Date.now(), read: false }, ...notifications()].slice(0, 200));
}

export const markAllNotificationsRead = () => notifications.set(notifications().map((item) => ({ ...item, read: true })));
export const clearNotifications = () => notifications.set([]);
