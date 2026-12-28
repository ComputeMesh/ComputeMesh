<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex, nofollow">
<title>Change password · ComputeMesh</title>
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
    <h1>Change password</h1>
    <p class="muted">Choose a new password for your account.</p>
    <#if messagesPerField.existsError('password','password-confirm')>
      <p class="alert" role="alert">${kcSanitize(messagesPerField.getFirstError('password','password-confirm'))?no_esc}</p>
    </#if>
    <label for="password-new">New password</label>
    <input id="password-new" name="password-new" type="password" autocomplete="new-password" autofocus required>
    <label for="password-confirm">Repeat new password</label>
    <input id="password-confirm" name="password-confirm" type="password" autocomplete="new-password" required>
    <button>Save password</button>
    <#if isAppInitiatedAction??><button class="secondary" name="cancel-aia" value="true" formnovalidate>Cancel</button></#if>
  </form>
</main>
</body>
</html>
