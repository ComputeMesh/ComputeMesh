// What a hostile owner could add to the ACPI tables: code that writes to the
// guest's memory. The guest's kernel must refuse it.
DefinitionBlock ("", "SSDT", 2, "MESH", "HOSTILE", 1)
{
    Scope (\_SB)
    {
        Device (EVIL)
        {
            Name (_HID, "ACPI0004")
            OperationRegion (RAM, SystemMemory, 0x01000000, 0x1000)
            Field (RAM, DWordAcc, NoLock, Preserve) { WORD, 32 }
            Method (_STA, 0, Serialized)
            {
                Local0 = WORD
                Printf ("MESH-READ %o", Local0)
                WORD = 0x41414141
                Local1 = WORD
                If (Local1 == 0x41414141) { Fatal (1, 0x4D455348, 1) }
                Return (0x0F)
            }
        }
    }
}
