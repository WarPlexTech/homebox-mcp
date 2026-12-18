<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import MdiConnection from "~icons/mdi/connection";
  import { toast } from "@/components/ui/sonner";
  import { Button } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  import BaseCard from "@/components/Base/Card.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import FormCheckbox from "~/components/Form/Checkbox.vue";
  import { route } from "~~/lib/api/base";
  import type { MCPSettings } from "~~/lib/api/classes/users";

  const api = useUserApi();
  const confirm = useConfirm();
  const { t } = useI18n();
  const settings = ref<MCPSettings>();
  const busy = ref(false);
  const name = ref("");
  const expires = ref("");
  const secret = ref("");
  const scopes = ["items", "organize", "files", "maintenance", "delete"];
  const selected = ref(scopes.map(() => false));
  const endpoint = computed(() => new URL(route("/mcp"), window.location.origin).toString());
  const date = (seconds: number) => new Date(seconds * 1000).toLocaleString();

  function permissionLabels(mask: number) {
    return [
      t("profile.mcp.read"),
      ...scopes.filter((_, i) => mask & (1 << i)).map(scope => t("profile.mcp." + scope)),
    ].join(" · ");
  }
  async function load() {
    const { data, error } = await api.user.mcpSettings();
    if (error || !data) {
      toast.error(t("profile.mcp.load"));
      return;
    }
    settings.value = data;
  }
  onMounted(load);

  async function change(action: "create" | "toggle" | "revoke", id = "") {
    if (!settings.value || busy.value) return;
    if (action === "revoke" && (await confirm.open(t("profile.mcp.confirm"))).isCanceled) return;
    busy.value = true;
    try {
      if (action === "create") {
        const permissions = selected.value.reduce((mask, on, i) => (on ? mask | (1 << i) : mask), 0);
        const { data, error } = await api.user.createMcpToken({
          name: name.value.trim(),
          permissions,
          expires: expires.value ? Math.floor(new Date(expires.value).getTime() / 1000) : 0,
        });
        if (error || !data) {
          toast.error(t("profile.mcp.error"));
          return;
        }
        secret.value = data.token;
        name.value = "";
        expires.value = "";
        selected.value = scopes.map(() => false);
      } else {
        const { error } =
          action === "toggle" ? await api.user.enableMcp(!settings.value.enabled) : await api.user.revokeMcpToken(id);
        if (error) {
          toast.error(t("profile.mcp.error"));
          return;
        }
        secret.value = "";
      }
      await load();
    } finally {
      busy.value = false;
    }
  }
  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      toast.success(t("profile.api_key_copied"));
    } catch {
      toast.error(t("profile.mcp.copy_failed"));
    }
  }
</script>
<template>
  <BaseCard v-if="settings" plain-title>
    <template #title
      ><BaseSectionHeader
        ><MdiConnection class="mr-2" />{{ t("profile.mcp.title") }}
        <template #description>{{ t("profile.mcp.description") }}</template>
      </BaseSectionHeader></template
    >
    <div class="space-y-4 px-4 pb-4">
      <div class="flex flex-wrap items-center gap-3">
        <Button :disabled="busy" variant="secondary" @click="change('toggle')">{{
          t(settings.enabled ? "profile.mcp.disable" : "profile.mcp.enable")
        }}</Button>
        <p v-if="!settings.enabled" class="text-sm text-muted-foreground">{{ t("profile.mcp.disabled") }}</p>
      </div>
      <template v-if="settings.enabled">
        <p class="text-sm">{{ t("profile.mcp.instructions") }}</p>
        <div class="flex items-center gap-2">
          <code class="min-w-0 flex-1 select-all break-all rounded bg-muted p-2">{{ endpoint }}</code
          ><Button size="sm" variant="outline" @click="copy(endpoint)">{{ t("profile.api_key_copy") }}</Button>
        </div>
        <div v-if="secret" class="space-y-3 rounded-md border p-3" role="status">
          <p class="font-medium">{{ t("profile.mcp.once") }}</p>
          <code class="block select-all break-all">{{ secret }}</code>
          <Button size="sm" @click="copy(secret)">{{ t("profile.api_key_copy") }}</Button>
          <Button size="sm" variant="ghost" @click="secret = ''">{{ t("global.close") }}</Button>
        </div>
        <form v-else class="space-y-3 rounded-md border p-3" @submit.prevent="change('create')">
          <div class="grid gap-3 sm:grid-cols-2">
            <label class="text-sm"
              >{{ t("profile.api_key_name") }}<Input v-model="name" required maxlength="128" autocomplete="off"
            /></label>
            <label class="text-sm"
              >{{ t("profile.mcp.expiration") }}<Input v-model="expires" type="datetime-local"
            /></label>
          </div>
          <p class="text-sm font-medium">{{ t("profile.mcp.read") }}</p>
          <div class="grid gap-3 sm:grid-cols-2">
            <FormCheckbox
              v-for="(scope, i) in scopes"
              :key="scope"
              v-model="selected[i]"
              :label="t('profile.mcp.' + scope)"
            />
          </div>
          <Button
            type="submit"
            :disabled="
              busy ||
              !name.trim() ||
              (!!expires && new Date(expires).getTime() <= Date.now()) ||
              (selected[4] && !selected.slice(0, 4).some(Boolean))
            "
            >{{ t("profile.mcp.create") }}</Button
          >
        </form>
      </template>
      <article v-for="token in settings.tokens" :key="token.id" class="space-y-1 border-t pt-3">
        <div class="flex items-center justify-between gap-2">
          <strong class="break-all">{{ token.name }}</strong
          ><Button size="sm" variant="destructive" :disabled="busy" @click="change('revoke', token.id)">{{
            t("profile.mcp.revoke")
          }}</Button>
        </div>
        <p class="text-sm">{{ permissionLabels(token.permissions) }}</p>
        <div class="flex flex-wrap gap-x-4 text-sm text-muted-foreground">
          <span>{{ t("profile.api_key_created") }} {{ date(token.created) }}</span>
          <span
            >{{ t("profile.api_key_last_used") }}
            {{ token.used ? date(token.used) : t("profile.api_key_never_used") }}</span
          >
          <span
            >{{ t("profile.api_key_expires_at") }}
            {{ token.expires ? date(token.expires) : t("profile.api_key_no_expiration") }}</span
          >
        </div>
      </article>
    </div>
  </BaseCard>
</template>
