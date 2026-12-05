// @ts-nocheck
/* eslint-disable */
// Fixture for scripts/ui-gates.test.ts. Never compiled into the app.

import { Dialog } from "@base-ui/react/dialog";
import * as BaseUi from "@base-ui/react";
const lazy = () => import("@base-ui/react/menu");

export const Fail = () => <Dialog.Root>{BaseUi}{lazy}</Dialog.Root>;
