<template>
  <div>
    <nav>
      <router-link to="/">Home</router-link>
      <router-link to="/login">Login</router-link>
      <router-link to="/about">About</router-link>
    </nav>

    <router-view /> <!-- This is where the routed component will render -->
  </div>
</template>