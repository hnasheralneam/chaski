$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
[System.Windows.Forms.Application]::EnableVisualStyles()
[Console]::InputEncoding = [Text.UTF8Encoding]::new($false)
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
$request = [Console]::In.ReadToEnd() | ConvertFrom-Json
$form = New-Object System.Windows.Forms.Form
$form.Text = 'Chaski'
$form.StartPosition = 'CenterScreen'
$form.FormBorderStyle = 'FixedDialog'
$form.MaximizeBox = $false
$form.AutoScaleMode = 'Dpi'
$form.ClientSize = [Drawing.Size]::new(480,240)
$label = New-Object System.Windows.Forms.Label
$label.Text = $request.prompt
$label.UseMnemonic = $false
$label.SetBounds(18,18,444,135)
$form.Controls.Add($label)
$field = New-Object System.Windows.Forms.TextBox
if ($request.kind -in 'entry','password') {
    $field.UseSystemPasswordChar = $request.kind -eq 'password'
    $field.SetBounds(18,155,444,28)
    $form.Controls.Add($field)
}
$ok = New-Object System.Windows.Forms.Button
$ok.Text = if ($request.kind -eq 'question') { 'Allow' } else { 'OK' }
$script:accepted = $false
$ok.Add_Click({ $script:answer = $field.Text; $script:accepted = $true; $form.Close() })
$ok.SetBounds(362,194,100,32)
$form.Controls.Add($ok)
$form.AcceptButton = $ok
if ($request.kind -ne 'info') {
    $cancel = New-Object System.Windows.Forms.Button
    $cancel.Text = 'Cancel'
    $cancel.Add_Click({ $form.Close() })
    $cancel.SetBounds(250,194,100,32)
    $form.Controls.Add($cancel)
    $form.CancelButton = $cancel
    if ($request.kind -eq 'question') {
        $form.AcceptButton = $cancel
        $form.ActiveControl = $cancel
    }
}
[System.Windows.Forms.Application]::Run($form)
if (!$script:accepted) { exit 1 }
[Console]::Write((ConvertTo-Json -InputObject $script:answer -Compress))
