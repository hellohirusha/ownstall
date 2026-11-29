import * as Device from "expo-device";
import Constants from "expo-constants";
import { Platform } from "react-native";
import AsyncStorage from "@react-native-async-storage/async-storage";

import { API_URL } from "./apollo";
import { colors } from "../theme";

type NotificationsModule = typeof import("expo-notifications");

const isExpoGo = Constants.appOwnership === "expo";

export const pushSupported = !(isExpoGo && Platform.OS === "android");

let notificationsPromise: Promise<NotificationsModule> | null = null;

async function loadNotifications(): Promise<NotificationsModule | null> {
  if (!pushSupported) return null;

  if (!notificationsPromise) {
    notificationsPromise = import("expo-notifications").then(async (module) => {
      module.setNotificationHandler({
        handleNotification: async () => ({
          shouldPlaySound: true,
          shouldSetBadge: true,
          shouldShowBanner: true,
          shouldShowList: true,
        }),
      });
      return module;
    });
  }

  try {
    return await notificationsPromise;
  } catch (e) {
    notificationsPromise = null;
    console.log("expo-notifications unavailable:", e);
    return null;
  }
}

export async function registerForPushNotifications(): Promise<string | null> {
  if (!pushSupported) {
    console.log(
      "Push is not available in Expo Go on Android since SDK 53 — " +
        "run a development build to test it",
    );
    return null;
  }

  const Notifications = await loadNotifications();
  if (!Notifications) return null;

  if (!Device.isDevice) {
    console.log("Push notifications require a physical device");
    return null;
  }

  const { status: existingStatus } = await Notifications.getPermissionsAsync();
  let finalStatus = existingStatus;

  if (existingStatus !== "granted") {
    const { status } = await Notifications.requestPermissionsAsync();
    finalStatus = status;
  }

  if (finalStatus !== "granted") {
    console.log("Push notification permission denied");
    return null;
  }

  if (Platform.OS === "android") {
    await Notifications.setNotificationChannelAsync("default", {
      name: "Ownstall",
      importance: Notifications.AndroidImportance.MAX,
      vibrationPattern: [0, 250, 250, 250],
      lightColor: colors.brand[600],
    });
  }

  const projectId =
    Constants.expoConfig?.extra?.eas?.projectId ??
    Constants.easConfig?.projectId;

  if (!projectId) {
    console.log(
      "No EAS projectId configured — run `eas init` before using push notifications",
    );
    return null;
  }

  try {
    const tokenData = await Notifications.getExpoPushTokenAsync({ projectId });
    return tokenData.data;
  } catch (e) {
    console.log("Failed to get Expo push token:", e);
    return null;
  }
}

export async function savePushToken(token: string): Promise<void> {
  const accessToken = await AsyncStorage.getItem("access_token");
  if (!accessToken) return;

  try {
    const res = await fetch(`${API_URL}/query`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        Authorization: `Bearer ${accessToken}`,
      },
      body: JSON.stringify({
        query: `
          mutation RegisterDeviceToken($token: String!, $platform: String!) {
            registerDeviceToken(token: $token, platform: $platform) { id }
          }
        `,
        variables: {
          token,
          platform: Platform.OS,
        },
      }),
    });

    const body = await res.json();
    if (body.errors?.length) {
      console.error("Failed to register push token:", body.errors[0].message);
    }
  } catch (e) {
    console.error("Failed to register push token:", e);
  }
}

export async function initNotifications(): Promise<void> {
  try {
    const token = await registerForPushNotifications();
    if (token) {
      await savePushToken(token);
      await AsyncStorage.setItem("push_token", token);
    }
  } catch (e) {
    console.log("Push setup skipped:", e);
  }
}
