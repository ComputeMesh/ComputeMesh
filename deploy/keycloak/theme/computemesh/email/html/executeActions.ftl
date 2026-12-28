<#assign company = (user.attributes.company)!"">
<!doctype html>
<html lang="en">
<body style="margin:0;padding:0;background:#f4f5f7;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;color:#16202e">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#f4f5f7"><tr><td align="center" style="padding:32px 16px">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:560px;background:#ffffff;border:1px solid #e4e7ec;border-radius:12px;overflow:hidden">
<tr><td style="background:#121826;padding:20px 32px;color:#ffffff;font-size:18px;font-weight:700">ComputeMesh</td></tr>
<tr><td style="padding:32px">
<h1 style="margin:0 0 16px;font-size:22px;line-height:1.3">You're invited<#if company?has_content> to join ${company}</#if></h1>
<p style="margin:0 0 16px;font-size:15px;line-height:1.6">Hello ${(user.firstName)!""},</p>
<p style="margin:0 0 24px;font-size:15px;line-height:1.6">An account has been created for you on ComputeMesh, where companies share computers and run work on each other's hardware. Set your password to get started.</p>
<table role="presentation" cellpadding="0" cellspacing="0"><tr><td style="background:#1d4ed8;border-radius:8px">
<a href="${link}" style="display:inline-block;padding:13px 28px;color:#ffffff;font-size:15px;font-weight:600;text-decoration:none">Set your password</a>
</td></tr></table>
<p style="margin:24px 0 0;font-size:14px;line-height:1.6;color:#667085">You sign in with <strong>${(user.email)!""}</strong>. The link works once and expires in ${linkExpirationFormatter(linkExpiration)}.</p>
<p style="margin:20px 0 0;padding-top:20px;border-top:1px solid #e4e7ec;font-size:12px;line-height:1.6;color:#667085">If the button does not work, copy this address into your browser:<br><a href="${link}" style="color:#1d4ed8;word-break:break-all">${link}</a></p>
</td></tr>
</table>
<p style="max-width:560px;margin:16px 0 0;font-size:12px;line-height:1.6;color:#98a2b3">You received this because someone added this address to ComputeMesh. If you did not expect it, ignore this email.</p>
</td></tr></table>
</body>
</html>
