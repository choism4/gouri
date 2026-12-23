# Prints the names of the buttons on the taskbar, one per line.
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
$ae = [Windows.Automation.AutomationElement]
$cls = New-Object Windows.Automation.PropertyCondition($ae::ClassNameProperty, 'Shell_TrayWnd')
$tray = $ae::RootElement.FindFirst([Windows.Automation.TreeScope]::Children, $cls)
if (-not $tray) { 'NO TASKBAR'; exit }
$btn = New-Object Windows.Automation.PropertyCondition($ae::ControlTypeProperty, [Windows.Automation.ControlType]::Button)
foreach ($b in $tray.FindAll([Windows.Automation.TreeScope]::Descendants, $btn)) { $b.Current.Name }
