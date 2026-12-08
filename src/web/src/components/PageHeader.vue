<script setup>
defineProps({ title: String, description: String });
</script>
<template>
  <header class="page-heading">
    <a-breadcrumb
      ><a-breadcrumb-item>Easy Deploy</a-breadcrumb-item
      ><a-breadcrumb-item>{{ title }}</a-breadcrumb-item></a-breadcrumb
    >
    <div class="heading-row">
      <div>
        <h1>{{ title }}</h1>
        <p v-if="description" class="muted">{{ description }}</p>
      </div>
      <a-space><slot /></a-space>
    </div>
  </header>
</template>
