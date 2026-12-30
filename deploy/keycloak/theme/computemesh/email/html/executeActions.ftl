<#-- "example-labs-gmbh" is written "Example Labs GmbH", as everywhere else. -->
<#assign forms = {"gmbh":"GmbH","mbh":"mbH","ag":"AG","se":"SE","kg":"KG","kgaa":"KGaA","ug":"UG","ohg":"OHG","gbr":"GbR","ltd":"Ltd","llc":"LLC","plc":"PLC","bv":"BV","nv":"NV","sa":"SA","sas":"SAS","srl":"SRL","spa":"SpA","ab":"AB","oy":"Oy"}>
<#assign short = {"ai":"AI","it":"IT","gpu":"GPU","hpc":"HPC","eu":"EU"}>
<#assign slug = (user.attributes.company)!"">
<#assign company = slug>
<#if slug?matches("[a-z0-9]+(-[a-z0-9]+)*")>
<#assign company = "">
<#list slug?split("-") as w><#assign company = company + (w?index gt 0)?then(" ", "") + ((w?index gt 0 && w?index gte slug?split("-")?size - 2)?then(forms[w]!"", "")?has_content)?then(forms[w]!"", short[w]!((w?index gt 0 && (w == "and" || w == "of"))?then(w, w?cap_first)))></#list>
</#if>
<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><meta name="color-scheme" content="light"></head>
<body style="margin:0;padding:0;background:#f4f5f7;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;color:#101828">
<div style="display:none;max-height:0;overflow:hidden">Choose a password to start using ComputeMesh.</div>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#f4f5f7"><tr><td align="center" style="padding:36px 16px">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:580px;text-align:left">
<tr><td style="background:#ffffff;border:1px solid #e4e7ec;border-top:4px solid #1d4ed8;border-radius:12px;padding:28px 36px 36px">
<p style="margin:0 0 28px;font-size:17px;font-weight:700">ComputeMesh</p>
<h1 style="margin:0;font-size:22px;line-height:1.35;font-weight:700">You're invited<#if company?has_content> to join ${company}</#if></h1>
<p style="margin:12px 0 0;color:#475467;font-size:15px;line-height:1.6">Hello<#if (user.firstName)?has_content> ${user.firstName}</#if>,</p>
<p style="margin:12px 0 0;color:#475467;font-size:15px;line-height:1.6">An account was created for you on ComputeMesh, where companies share computers and run work on each other's hardware. Choose a password to get started.</p>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="margin:22px 0 0;border:1px solid #eaecf0;border-radius:10px;border-collapse:separate">
<#if company?has_content><tr><td style="padding:11px 16px;width:130px;color:#667085;font-size:14px;vertical-align:top">Company</td><td style="padding:11px 16px 11px 0;font-size:14px;font-weight:500">${company}</td></tr></#if>
<tr><td style="border-top:1px solid #eaecf0;padding:11px 16px;width:130px;color:#667085;font-size:14px;vertical-align:top">You sign in with</td><td style="border-top:1px solid #eaecf0;padding:11px 16px 11px 0;font-size:14px;font-weight:500;word-break:break-word">${(user.email)!""}</td></tr>
<tr><td style="border-top:1px solid #eaecf0;padding:11px 16px;width:130px;color:#667085;font-size:14px;vertical-align:top">Link valid for</td><td style="border-top:1px solid #eaecf0;padding:11px 16px 11px 0;font-size:14px;font-weight:500">${linkExpirationFormatter(linkExpiration)}, once</td></tr>
</table>
<table role="presentation" cellpadding="0" cellspacing="0" style="margin:26px 0 0"><tr><td style="background:#1d4ed8;border-radius:8px"><a href="${link}" style="display:inline-block;padding:12px 24px;color:#ffffff;font-size:15px;font-weight:600;text-decoration:none">Choose a password</a></td></tr></table>
<p style="margin:26px 0 0;font-size:12px;line-height:1.6;color:#667085">If the button does not work, copy this address into your browser:<br><a href="${link}" style="color:#1d4ed8;word-break:break-all">${link}</a></p>
</td></tr>
<tr><td align="center" style="padding:22px 20px 0;color:#667085;font-size:12px;line-height:1.6"><p style="margin:0 0 6px">You receive this email because someone added this address to ComputeMesh. If you did not expect it, ignore it.</p><p style="margin:0">ComputeMesh. This is an automatic message; replies are not read.</p></td></tr>
</table></td></tr></table>
</body>
</html>
