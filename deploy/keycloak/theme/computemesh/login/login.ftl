<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex, nofollow">
<title>Sign in · ComputeMesh</title>
<link rel="stylesheet" href="${url.resourcesPath}/css/signin.css">
</head>
<body>
<aside>
  <div class="brand"><span class="logo"></span>ComputeMesh</div>
  <div>
    <h2>Put your company's idle computers to work</h2>
    <ul>
      <li>Ready-made job types, or your own container</li>
      <li>No network access for running jobs</li>
      <li>One workspace for your whole company</li>
      <li>Share your own hardware when it is idle</li>
    </ul>
  </div>
  <p>Early version · no real payments yet</p>
</aside>
<main>
  <form action="${url.loginAction}" method="post">
    <h1>Sign in</h1>
    <p class="muted">Use your ComputeMesh account.</p>
    <#if messagesPerField.existsError('username','password')>
      <p class="alert" role="alert">${kcSanitize(messagesPerField.getFirstError('username','password'))?no_esc}</p>
    <#elseif message?has_content>
      <p class="alert" role="alert">${kcSanitize(message.summary)?no_esc}</p>
    </#if>
    <#if !usernameHidden??>
      <label for="username">Username or email</label>
      <input id="username" name="username" value="${(login.username!'')}" autocomplete="username" autofocus required>
    </#if>
    <label for="password">Password</label>
    <input id="password" name="password" type="password" autocomplete="current-password" required>
    <input type="hidden" name="credentialId" value="<#if auth.selectedCredential?has_content>${auth.selectedCredential}</#if>">
    <button name="login">Sign in</button>
    <p class="muted small">No account? Ask your ComputeMesh operator.</p>
  </form>
</main>
</body>
</html>
